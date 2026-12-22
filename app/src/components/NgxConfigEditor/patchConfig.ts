import type { NgxConfig, NgxDirective } from '@/api/ngx'

function directivesKey(directives: NgxDirective[] = []) {
  return JSON.stringify(directives.map(d => [d.directive, d.params, d.comments ?? '']))
}

/**
 * Copies a configuration the backend rewrote into the one being edited. Only
 * the parts that changed are replaced, so the directive and location editors
 * keep their own state for everything else.
 */
export function patchNgxConfig(current: NgxConfig, next?: NgxConfig) {
  next?.servers?.forEach((server, i) => {
    const target = current.servers?.[i]
    if (!target)
      return
    if (directivesKey(target.directives) !== directivesKey(server.directives))
      target.directives = server.directives
    server.locations?.forEach((location, j) => {
      const targetLocation = target.locations?.[j]
      if (targetLocation && targetLocation.content !== location.content)
        targetLocation.content = location.content
    })
  })
}
