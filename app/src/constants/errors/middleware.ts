export default {
  40000: () => $gettext('Invalid request format'),
  40001: () => $gettext('Decryption failed'),
  40002: () => $gettext('Form parse failed'),
  40003: () => $gettext('This request path cannot be forwarded to a remote node because it is not in canonical form'),
  40300: () => $gettext('This action is disabled in demo mode'),
  40301: () => $gettext('This remote node feed carries stored secrets and requires a token with write scope'),
  40302: () => $gettext('This route cannot be forwarded to a remote node because the node proxy does not enforce its authorization guard'),
  40303: () => $gettext('This request cannot be forwarded to the remote node because the node is disabled'),
  40305: () => $gettext('Your account is read-only'),
  40304: () => $gettext('Configuration files on this remote node are hidden from read-only service tokens until the node is upgraded'),
  40306: () => $gettext('Service tokens are not accepted for the HTTP endpoints of a plugin on a remote node. Call that node directly with one of its own service tokens'),
  40307: () => $gettext('Paths and user agents of requests are only shown to administrators'),
}
