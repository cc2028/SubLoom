package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadEnvPrecedenceAndDefaults(t *testing.T) {
	tmp := t.TempDir()
	origWD, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(tmp); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(origWD) })

	if err := os.WriteFile(filepath.Join(tmp, "env.test"), []byte("PORT=7901\nDB_PATH=./data/from-test-file.db\nCORS_ORIGINS=http://127.0.0.1:7902\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmp, "env.prod"), []byte("PORT=7901\nDB_PATH=./data/from-prod-file.db\nCORS_ORIGINS=*\nGIN_MODE=release\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	// Default APP_ENV=test reads env.test, and explicit env overrides file value.
	t.Setenv("APP_ENV", "")
	t.Setenv("PORT", "")
	t.Setenv("DB_PATH", "")
	t.Setenv("CORS_ORIGINS", "")
	t.Setenv("GIN_MODE", "")

	cfg := Load()
	if cfg.AppEnv != "test" || cfg.Port != "7901" || cfg.DBPath != "./data/from-test-file.db" || cfg.CORSOrigins != "http://127.0.0.1:7902" {
		t.Fatalf("unexpected test config: %+v", cfg)
	}

	// Explicit process env overrides env.prod
	t.Setenv("APP_ENV", "prod")
	t.Setenv("PORT", "9901")
	cfgProd := Load()
	if cfgProd.AppEnv != "prod" || cfgProd.Port != "9901" || cfgProd.DBPath != "./data/from-prod-file.db" || cfgProd.CORSOrigins != "*" || cfgProd.GinMode != "release" {
		t.Fatalf("unexpected prod config: %+v", cfgProd)
	}
}

func TestResolveDBPathForExe(t *testing.T) {
	exe := filepath.Join("/opt", "subloom", "backend", "bin", "main")
	got := resolveDBPathForExe("./data/sub-test.db", exe)
	want := filepath.Join("/opt", "subloom", "backend", "bin", "data", "sub-test.db")
	if got != want {
		t.Fatalf("expected %q, got %q", want, got)
	}

	// Temp go test / go-build executables keep relative path as-is.
	testExe := filepath.Join(os.TempDir(), "go-build123", "b001", "config.test")
	if gotTest := resolveDBPathForExe("./data/sub-test.db", testExe); gotTest != "./data/sub-test.db" {
		t.Fatalf("expected relative path unchanged for test exe, got %q", gotTest)
	}

	// Special SQLite DSNs and absolute paths remain untouched.
	for _, special := range []string{":memory:", "file::memory:?cache=shared", filepath.Join("/var", "lib", "sub.db")} {
		if gotSpecial := resolveDBPathForExe(special, exe); gotSpecial != special {
			t.Fatalf("expected %q unchanged, got %q", special, gotSpecial)
		}
	}

	// AppMihomoBinPath resolves bin/mihomo relative to compiled main binary dir.
	gotMihomo := appMihomoBinPathForExe(exe)
	wantMihomo := filepath.Join("/opt", "subloom", "backend", "bin", "bin", mihomoBinaryName())
	if gotMihomo != wantMihomo {
		t.Fatalf("expected %q, got %q", wantMihomo, gotMihomo)
	}
}

func TestAdminPasswordResolutionAndGeneration(t *testing.T) {
	tmp := t.TempDir()
	dataEnv := filepath.Join(tmp, "data", ".env")

	// 1. No env and no data/.env -> generates 8-char alphanumeric password and writes data/.env
	t.Setenv("ADMIN_PASSWORD", "")
	pwd1, gen1 := resolveAdminPassword(dataEnv)
	if !gen1 || len(pwd1) != 8 {
		t.Fatalf("expected generated 8-char password, got gen=%v pwd=%q", gen1, pwd1)
	}
	for _, ch := range pwd1 {
		if !((ch >= '0' && ch <= '9') || (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z')) {
			t.Fatalf("unexpected char %q in generated password %q", ch, pwd1)
		}
	}

	// 2. Subsequent call reads persisted password from data/.env without regenerating
	pwd2, gen2 := resolveAdminPassword(dataEnv)
	if gen2 || pwd2 != pwd1 {
		t.Fatalf("expected reading persisted password %q, got gen=%v pwd=%q", pwd1, gen2, pwd2)
	}

	// 3. Explicit process env ADMIN_PASSWORD takes precedence over data/.env
	t.Setenv("ADMIN_PASSWORD", "envSecret99")
	pwd3, gen3 := resolveAdminPassword(dataEnv)
	if gen3 || pwd3 != "envSecret99" {
		t.Fatalf("expected env password override, got gen=%v pwd=%q", gen3, pwd3)
	}
}
