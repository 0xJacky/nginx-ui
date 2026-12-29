import DefaultTheme from 'vitepress/theme'
import type { Theme } from 'vitepress'
import Diagram from './diagram/Diagram.vue'
import Layout from './Layout.vue'
import './styles/custom.less'
import './styles/diagram.less'

export default {
    extends: DefaultTheme,
    Layout: Layout,
    enhanceApp({ app }) {
        app.component('Diagram', Diagram)
    }
} satisfies Theme
