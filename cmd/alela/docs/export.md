# Static export

`alela export -o NEW_DIR [--base /PATH/] [DIR]` prerenders a trusted single-site
Alela project with the real compiler into a new directory containing HTML and
public assets. The output requires no Go server. GitHub Pages and ordinary
static file servers are suitable. The original project and its generated
bundle are not rewritten; an existing destination is refused.

    alela export -o dist --base /my-repository/ .
    # Publish dist as the root of your GitHub Pages project site.

Each literal GET page becomes `index.html` at its route directory; a fallback
becomes `404.html`. The usual layouts and components are rendered at build
time. The output includes static assets, raw WASM and the client-side WASM
loader; it includes a .nojekyll marker.

The first version deliberately refuses multi-site applications, dynamic
route parameters, API routes, request loaders/server middleware, and pages
referencing the live runtime. When a publication allowlist is configured,
unlisted pages are refused rather than inadvertently published. It does not
execute main.go or start a listener. The templates and imported Go packages
are executable trusted project code, as in normal Alela rendering; review
their public output before deployment.

`--base` rebases root-relative HTML URL attributes for project Pages hosting.
Links inside JavaScript/CSS, root-relative srcset and absolute canonical
metadata are not rewritten; use relative URLs or correct public metadata.
The built-in WASM loader's paths follow the base. Use client-side code or
public build-time data for interaction; HTTP APIs, account sessions, server
actions, and live updates need a real backend.

Static hosting does not inherit Alela's runtime CSP nonces or HTTP headers.
Configure the static host's own policies and do not export secrets, account
data, or private routes. Only public assets and rendered HTML are published.
