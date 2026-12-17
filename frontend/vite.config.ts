import fs from 'fs'
import path from 'path'
import { defineConfig } from 'vite'
import react from '@vitejs/plugin-react'

function loadRootEnv(mode: string): Record<string, string> {
  const envFile = path.resolve(__dirname, `env.${mode}`)
  const vars: Record<string, string> = {}
  if (fs.existsSync(envFile)) {
    const raw = fs.readFileSync(envFile, 'utf-8')
    for (const rawLine of raw.split(/\r?\n/)) {
      const line = rawLine.trim()
      if (!line || line.startsWith('#')) continue
      const eqIdx = line.indexOf('=')
      if (eqIdx <= 0) continue
      const key = line.slice(0, eqIdx).trim()
      let val = line.slice(eqIdx + 1).trim()
      if (
        val.length >= 2 &&
        ((val.startsWith('"') && val.endsWith('"')) || (val.startsWith("'") && val.endsWith("'")))
      ) {
        val = val.slice(1, -1)
      }
      if (key.startsWith('VITE_')) {
        vars[key] = val
      }
    }
  }
  for (const [key, val] of Object.entries(process.env)) {
    if (key.startsWith('VITE_') && val !== undefined) {
      vars[key] = val
    }
  }
  return vars
}

export default defineConfig(({ mode }) => {
  const envVars = loadRootEnv(mode)
  const versionFile = path.resolve(__dirname, '..', 'VERSION')
  const fileVersion = fs.existsSync(versionFile) ? fs.readFileSync(versionFile, 'utf-8').trim() : ''
  if (!envVars.VITE_APP_VERSION) {
    envVars.VITE_APP_VERSION = fileVersion || '1.0.0'
  }
  const define: Record<string, string> = {}
  for (const [key, val] of Object.entries(envVars)) {
    define[`import.meta.env.${key}`] = JSON.stringify(val)
  }

  return {
    root: path.resolve(__dirname, 'src'),
    envDir: __dirname,
    plugins: [react()],
    define,
    css: {
      postcss: __dirname,
    },
    resolve: {
      alias: {
        '@': path.resolve(__dirname, 'src'),
      },
    },
    server: {
      host: '0.0.0.0',
      port: 7902,
      strictPort: true,
    },
    preview: {
      host: '0.0.0.0',
      port: 7902,
      strictPort: true,
    },
    build: {
      outDir: path.resolve(__dirname, 'bin'),
      emptyOutDir: true,
      sourcemap: false,
      rollupOptions: {
        output: {
          manualChunks: {
            'vendor-react': ['react', 'react-dom', 'react-router-dom'],
            'vendor-query': ['@tanstack/react-query', '@tanstack/react-table'],
            'vendor-ui': [
              'lucide-react',
              'qrcode.react',
              '@radix-ui/react-dialog',
              '@radix-ui/react-switch',
              '@radix-ui/react-tabs',
            ],
          },
        },
      },
    },
  }
})
