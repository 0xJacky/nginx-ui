import { createHash } from 'node:crypto'
import type { MarkdownOptions } from 'vitepress'
import { createMermaid } from 'mermaid'

// Diagrams are drawn while the site is built, so pages need no script for them.
// Their colors are CSS variables set in theme/styles/diagram.less, which is how
// they follow the dark theme.
const mermaid = createMermaid()
mermaid.initialize({ theme: 'base', flowchart: { minNodeWidth: 72, wrappingWidth: 240, nodeSpacing: 32, rankSpacing: 36, padding: 14 } })
await mermaid.preload({ types: ['flowchart'], themes: ['base'] })

// The width of the text column. Diagrams are laid out to fit, not shrunk to fit.
const contentWidth = 688

/** Turns ```mermaid blocks into inline SVG. The accTitle line becomes the caption. */
export const mermaidMarkdown: NonNullable<MarkdownOptions['config']> = (md) => {
  const fence = md.renderer.rules.fence!

  md.renderer.rules.fence = (tokens, idx, options, env, self) => {
    const token = tokens[idx]
    if (token.info.trim() !== 'mermaid')
      return fence(tokens, idx, options, env, self)

    const title = token.content.match(/^\s*accTitle:\s*(.+)$/m)?.[1].trim()
    if (!title || !/^\s*accDescr\b/m.test(token.content))
      throw new Error(`${env.relativePath}: a mermaid diagram needs accTitle and accDescr`)

    // The same text can appear in several pages, and an id must be unique in one.
    const id = `diagram-${createHash('sha256').update(token.content).digest('hex').slice(0, 8)}-${idx}`
    const { svg } = mermaid.renderSync(token.content, { id, availableWidth: contentWidth })

    const width = svg.match(/viewBox="0 0 ([\d.]+)/)![1]

    return `<figure class="diagram" style="--diagram-width:${width}px" v-pre><div class="diagram-canvas">${svg}</div>`
      + `<figcaption>${md.utils.escapeHtml(title)}</figcaption></figure>\n`
  }
}
