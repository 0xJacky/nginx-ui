<script setup lang="ts">
import { computed } from 'vue'
import { useData, withBase } from 'vitepress'

interface CardFeature {
  name: string
  detail: string
}

interface CardText {
  locale: string
  eyebrow: string
  headline: string
  features: CardFeature[]
  requirement: string
  action: string
}

const texts: Record<string, CardText> = {
  'en': {
    locale: 'en',
    eyebrow: 'uTerm, also by the author of Nginx UI',
    headline: 'Servers, coding agents and your Mac, in one app',
    features: [
      { name: 'Servers', detail: 'Ghostty-based SSH terminal, SFTP, multi-host commands, port forwarding (Mac).' },
      { name: 'Coding agents', detail: 'Continue Claude Code, Codex and Antigravity sessions, and approve Claude\'s plans in the console.' },
      { name: 'Remote Mac', detail: 'Your Mac\'s terminals, desktop or a single window on iPhone and iPad.' },
    ],
    requirement: 'macOS 26+ on Apple silicon, iOS / iPadOS 18+. Hosts and Mac control on iPhone and iPad need uTerm Pro. AGPL-3.0.',
    action: 'See uTerm',
  },
  'zh-CN': {
    locale: 'zh_CN',
    eyebrow: 'uTerm · Nginx UI 作者的另一个项目',
    headline: '管服务器、跑 AI 编码、远程控制 Mac，都在一个 App 里',
    features: [
      { name: '服务器', detail: 'Ghostty 引擎的 SSH 终端、SFTP、多主机并行执行，Mac 上还有端口转发。' },
      { name: 'AI 编码', detail: '接着聊 Claude Code、Codex、Antigravity 的会话，在控制台里批准 Claude 的计划。' },
      { name: '远程控制 Mac', detail: '在 iPhone 或 iPad 上用 Mac 的终端，看整个桌面或只看一个窗口。' },
    ],
    requirement: 'macOS 26+（Apple 芯片）、iOS / iPadOS 18+。iPhone 与 iPad 版连接主机、远程控制 Mac 需要 uTerm Pro。AGPL-3.0 开源。',
    action: '了解 uTerm',
  },
  'zh-TW': {
    locale: 'zh_TW',
    eyebrow: 'uTerm · Nginx UI 作者的另一個專案',
    headline: '管伺服器、跑 AI 程式開發、遠端控制 Mac，都在一個 App 裡',
    features: [
      { name: '伺服器', detail: 'Ghostty 引擎的 SSH 終端機、SFTP、多主機平行執行，Mac 上還有連接埠轉送。' },
      { name: 'AI 程式開發', detail: '接著聊 Claude Code、Codex、Antigravity 的工作階段，在控制台裡核准 Claude 的計畫。' },
      { name: '遠端控制 Mac', detail: '在 iPhone 或 iPad 上用 Mac 的終端機，看整個桌面或只看一個視窗。' },
    ],
    requirement: 'macOS 26+（Apple 晶片）、iOS / iPadOS 18+。iPhone 與 iPad 版連線主機、遠端控制 Mac 需要 uTerm Pro。AGPL-3.0 開源。',
    action: '了解 uTerm',
  },
}

const { lang } = useData()
const text = computed(() => texts[lang.value] ?? texts.en)
</script>

<template>
  <div class="uterm">
    <div class="uterm-inner">
      <img class="uterm-icon" :src="withBase('/assets/uterm-icon.png')" alt="" width="56" height="56">
      <div>
        <p class="uterm-eyebrow">{{ text.eyebrow }}</p>
        <h2 class="uterm-headline">{{ text.headline }}</h2>
        <dl class="uterm-features">
          <div v-for="feature in text.features" :key="feature.name">
            <dt>{{ feature.name }}</dt>
            <dd>{{ feature.detail }}</dd>
          </div>
        </dl>
        <p class="uterm-requirement">{{ text.requirement }}</p>
        <!-- target makes the VitePress router leave this server side redirect alone -->
        <a class="uterm-action" :href="`/go/uterm/home/${text.locale}`" target="_blank" rel="noopener">{{ text.action }} →</a>
      </div>
    </div>
  </div>
</template>

<style scoped lang="less">
// The hero below pulls itself up under the nav bar with a negative margin, so
// the card has to stack above it to stay clickable.
.uterm {
  position: relative;
  z-index: 1;
  padding: 24px 24px 0;
}

.uterm-inner {
  display: flex;
  gap: 20px;
  max-width: 1152px;
  margin: 0 auto;
  padding: 24px;
  border-radius: 12px;
  background-color: var(--vp-c-bg-soft);
}

.uterm-icon {
  flex: none;
  align-self: flex-start;
  margin: 0;
}

.uterm-eyebrow,
.uterm-requirement {
  margin: 0;
  font-size: 13px;
  line-height: 20px;
  color: var(--vp-c-text-2);
}

.uterm-headline {
  margin: 4px 0 8px;
  font-size: 20px;
  line-height: 28px;
  font-weight: 600;
}

.uterm-features {
  display: grid;
  grid-template-columns: repeat(3, 1fr);
  gap: 24px;
  margin: 0 0 12px;
  font-size: 14px;
  line-height: 22px;

  dt {
    font-weight: 600;
  }

  dd {
    margin: 0;
  }
}

.uterm-action {
  display: inline-block;
  margin-top: 12px;
  font-size: 14px;
  font-weight: 500;
  color: var(--vp-c-brand-1);
}

@media (min-width: 640px) {
  .uterm {
    padding: 24px 48px 0;
  }
}

@media (min-width: 960px) {
  .uterm {
    padding: 24px 64px 0;
  }
}

@media (max-width: 959px) {
  .uterm-features {
    grid-template-columns: 1fr;
    gap: 8px;
  }
}

@media (max-width: 639px) {
  .uterm {
    padding-top: 16px;
  }

  .uterm-inner {
    padding: 16px;
  }

  .uterm-icon {
    display: none;
  }

  .uterm-headline {
    font-size: 18px;
    line-height: 26px;
  }

  .uterm-features {
    gap: 6px;
    line-height: 20px;

    dt,
    dd {
      display: inline;
    }

    dt::after {
      content: ' ';
      white-space: pre;
    }
  }

  .uterm-requirement {
    font-size: 12px;
    line-height: 18px;
  }

  .uterm-action {
    margin-top: 8px;
  }
}
</style>
