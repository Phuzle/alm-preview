# alm-preview extension: privacy

The alm-preview browser extension collects no personal data and sends nothing
to any remote server.

- It talks only to the alm-preview service on your own computer, at
  `https://preview.localhost` (127.0.0.1), and to the preview pages at
  `*.localhost` addresses that you open.
- It stores, in the browser's local extension storage, the pairing token for
  that local service and your banner setting. Removing the extension or
  unpairing (`alm pv pair rm` or the popup's Unpair) deletes the token.
- It sets a request header on a tab only when you pick a backend for that tab,
  and only for `*.localhost` addresses.
- No analytics, no tracking, no remote code.

Questions: https://github.com/phuzle/alm-preview/issues
