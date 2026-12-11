import { storeToRefs } from 'pinia'
import { useSiteEditorStore } from '../components/SiteEditor/store'
import { addMissingTLSListens, DEFAULT_LISTEN } from './listenParams'

export { hasTLSListen, isIPv6Listen } from './listenParams'

// useTLSDirectives provides helpers that write SSL directives into the
// currently edited server block.
export function useTLSDirectives() {
  const editorStore = useSiteEditorStore()
  const { curServerDirectives, curDirectivesMap } = storeToRefs(editorStore)

  function ensureDirective(directive: string, params: string, insertIndex?: number) {
    if (!curServerDirectives.value)
      curServerDirectives.value = []

    const existingDirective = curServerDirectives.value.find(v => v.directive === directive)
    if (existingDirective) {
      existingDirective.params = params
      return
    }

    const directiveItem = { directive, params }
    if (insertIndex === undefined || insertIndex < 0 || insertIndex > curServerDirectives.value.length) {
      curServerDirectives.value.push(directiveItem)
      return
    }
    curServerDirectives.value.splice(insertIndex, 0, directiveItem)
  }

  // httpsListen comes from getListenDefaults, so the listens follow the listen
  // address settings of the node.
  function ensureTLSDirectives(sslCertificate: string, sslCertificateKey: string, httpsListen: string[] = DEFAULT_LISTEN.https) {
    if (!curServerDirectives.value)
      curServerDirectives.value = []

    addMissingTLSListens(curServerDirectives.value, httpsListen)

    const serverNameIdx = curDirectivesMap.value.server_name?.[0]?.idx ?? (curServerDirectives.value.length - 1)
    ensureDirective('ssl_certificate', sslCertificate, serverNameIdx + 1)

    const sslCertificateIndex = curServerDirectives.value.findIndex(v => v.directive === 'ssl_certificate')
    ensureDirective('ssl_certificate_key', sslCertificateKey, sslCertificateIndex + 1)
  }

  return { ensureTLSDirectives }
}
