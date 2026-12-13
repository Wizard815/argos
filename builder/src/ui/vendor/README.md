# vendor

`meshview.js` is three.js 0.187.0 (MIT) with GLTFLoader and OrbitControls, bundled and minified so the
Images page can show GLB models with no build step and nothing fetched from the internet. It exports
`showMesh(container, url, onError) -> dispose`.

Rebuild it from `ui/` (where three is a pinned dependency) with the entry file `meshview-entry.js` next to it:

```bash
cd ui && cp ../builder/src/ui/vendor/meshview-entry.js ./mv.tmp.js && \
  npx esbuild mv.tmp.js --bundle --minify --format=esm --legal-comments=eof \
  --outfile=../builder/src/ui/vendor/meshview.js && rm mv.tmp.js
```
