import DefaultTheme from 'vitepress/theme'
import Layout from './Layout.vue'
import './styles/custom.less'
import './styles/diagram.less'

export default {
    extends: DefaultTheme,
    Layout: Layout
}
