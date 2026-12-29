import hljs from 'highlight.js/lib/common'
import apache from 'highlight.js/lib/languages/apache'
import dockerfile from 'highlight.js/lib/languages/dockerfile'
import http from 'highlight.js/lib/languages/http'
import nginx from 'highlight.js/lib/languages/nginx'
import powershell from 'highlight.js/lib/languages/powershell'
import { Marked } from 'marked'
import { markedHighlight } from 'marked-highlight'
import 'highlight.js/styles/vs2015.css'

// Languages server questions need on top of the common set.
hljs.registerLanguage('apache', apache)
hljs.registerLanguage('dockerfile', dockerfile)
hljs.registerLanguage('http', http)
hljs.registerLanguage('nginx', nginx)
hljs.registerLanguage('powershell', powershell)

// Markdown renderer
export const marked = new Marked(
  markedHighlight({
    langPrefix: 'hljs language-',
    highlight(code, lang) {
      const language = hljs.getLanguage(lang)
        ? lang
        : 'nginx'
      return hljs.highlight(code, { language }).value
    },
  }),
)

// Basic marked options
marked.setOptions({
  pedantic: false,
  gfm: true,
  breaks: false,
})
