import type { Plugin } from 'vite'
import { readFile, writeFile } from 'node:fs/promises'
import { join } from 'node:path'
import { fileURLToPath, URL } from 'node:url'
import { promisify } from 'node:util'
import { gzip } from 'node:zlib'
import { AntdvNextResolver } from '@antdv-next/auto-import-resolver'
import vue from '@vitejs/plugin-vue'
import vueJsx from '@vitejs/plugin-vue-jsx'
import UnoCSS from 'unocss/vite'
import AutoImport from 'unplugin-auto-import/vite'
import Components from 'unplugin-vue-components/vite'
import DefineOptions from 'unplugin-vue-define-options/vite'
import { defineConfig, loadEnv } from 'vite'
import vitePluginBuildId from 'vite-plugin-build-id'
import svgLoader from 'vite-svg-loader'
import { resolveSharedVersions } from './shared-versions'

const gzipAsync = promisify(gzip)

/**
 * Writes a .gz copy next to every script and stylesheet. The server sends that
 * copy as it is, see internal/middleware/assets.go, so it never compresses at
 * run time.
 */
function precompress(): Plugin {
  return {
    name: 'nginx-ui:precompress',
    apply: 'build',
    async writeBundle({ dir = '' }, bundle) {
      const names = Object.keys(bundle).filter(name => /\.(?:js|css)$/.test(name))
      await Promise.all(names.map(async name => {
        const file = join(dir, name)
        const content = await readFile(file)
        if (content.length > 1024)
          await writeFile(`${file}.gz`, await gzipAsync(content, { level: 9 }))
      }))
    },
  }
}

// https://vitejs.dev/config/
export default defineConfig(({ mode }) => {
  const env = loadEnv(mode, process.cwd(), '')

  return {
    define: {
      __NGINX_UI_SHARED_VERSIONS__: JSON.stringify(resolveSharedVersions()),
    },
    base: './',
    resolve: {
      dedupe: [
        'vue',
        'vue-router',
        'pinia',
      ],
      alias: {
        '@': fileURLToPath(new URL('./src', import.meta.url)),
      },
      extensions: [
        '.mjs',
        '.js',
        '.ts',
        '.jsx',
        '.tsx',
        '.json',
        '.vue',
        '.less',
      ],
    },
    plugins: [
      vue(),
      vueJsx(),
      vitePluginBuildId(),
      svgLoader(),
      UnoCSS(),
      Components({
        resolvers: [
          AntdvNextResolver(),
        ],
        directoryAsNamespace: true,
      }),
      AutoImport({
        imports: [
          'vue',
          'vue-router',
          'pinia',
          {
            '@/gettext': [
              '$gettext',
              '$pgettext',
              '$ngettext',
              '$npgettext',
            ],
          },
          {
            '@/language': ['T'],
          },
          {
            '@/composables/useGlobalApp': ['useGlobalApp'],
          },
          {
            'antdv-next': [
              'App',
            ],
          },
        ],
        vueTemplate: true,
        eslintrc: {
          enabled: true,
          filepath: '.eslint-auto-import.mjs',
        },
      }),
      DefineOptions(),
      precompress(),
    ],
    css: {
      preprocessorOptions: {
        less: {
          javascriptEnabled: true,
        },
      },
    },
    server: {
      port: Number.parseInt(env.VITE_PORT) || 3002,
      proxy: {
        '/api': {
          target: env.VITE_PROXY_TARGET || 'http://localhost:9001',
          // Keep the browser Origin header. Rewriting it makes websocket
          // authentication fail when the dev server and backend ports differ.
          changeOrigin: false,
          secure: false,
          ws: true,
        },
        // Plugin bundles, icons and pages are static files served by the backend.
        '/plugins': {
          target: env.VITE_PROXY_TARGET || 'http://localhost:9001',
          changeOrigin: false,
          secure: false,
        },
      },
    },
    build: {
      chunkSizeWarningLimit: 1500,
    },
    optimizeDeps: {
      include: [
        'antdv-next',
      ],
    },
  }
})
