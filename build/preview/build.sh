#!/bin/sh
# Builds the online preview into a folder: build/preview/build.sh OUT [VERSION]
set -e
cd "$(dirname "$0")"
out=$1; version=${2:-preview}
rm -rf "$out"; mkdir -p "$out"
cp -r ../../web/. "$out"; rm -f "$out"/*.go "$out"/*.mjs "$out"/package.json
cp preview.js "$(go env GOROOT)/lib/wasm/wasm_exec.js" "$out"
tmp=$(mktemp -d)
GOOS=js GOARCH=wasm go build -trimpath -ldflags "-s -w" -o "$tmp/app" .
go run . "$tmp/demo"
gzip -9nc "$tmp/app" | base64 -w0 > "$out/app.txt"; gzip -9nc "$tmp/demo" | base64 -w0 > "$out/demo.txt"; rm -r "$tmp"
node - "$out" "$version" <<'JS'
const fs = require('fs'), [, , out, version] = process.argv, size = f => fs.statSync(`${out}/${f}`).size;
const edit = (f, fn) => fs.writeFileSync(`${out}/${f}`, fn(fs.readFileSync(`${out}/${f}`, 'utf8')));
for (const f of ['app.js', 'ui/print.js', 'pages/about.js']) edit(f, s => s.replaceAll("'/img/", "'img/").replaceAll("'/fonts/", "'fonts/").replaceAll("'/style.css'", "'style.css'"));
edit('style.css', s => s.replaceAll('/fonts/', 'fonts/'));
edit('app.js', s => 'await window.previewStarted;\n' + s);
edit('index.html', s => s.replace(/(href|src)="\//g, '$1="')
  .replace('</title>', '</title>\n<meta name="claude:search" content="Live preview of a Persian right-to-left shop and accounting program for a medical equipment store, with sample data. Open the menu to try sales, purchases, stock, customers, cheques, accounting and the month report. Everything works in the page and is forgotten on reload.">')
  .replace('</head>', `<style>
#preview-load{position:fixed;inset:0;z-index:99;display:grid;place-content:center;justify-items:center;gap:16px;padding:24px;background:#17595f;color:#fff;text-align:center;font:17px/1.8 Vazirmatn,Tahoma,sans-serif}#preview-load img{width:112px;border-radius:50%;background:#fff}#preview-load h1{margin:0;font-size:32px}#preview-load p{margin:0}#preview-load progress{width:min(320px,80vw);accent-color:#7fd6cb}
.preview-tag{position:fixed;inset-block-end:0;inset-inline-start:0;z-index:30;margin:8px;padding:2px 10px;border-radius:6px;background:#17595f;color:#fff;font:13px/1.8 Vazirmatn,Tahoma,sans-serif;pointer-events:none;opacity:.92}.preview-note{position:fixed;inset-block-end:48px;inset-inline:16px;z-index:9999;max-width:420px;margin-inline:auto;padding:12px 16px;border-radius:8px;background:#222;color:#fff;text-align:center;font:15px/1.8 Vazirmatn,Tahoma,sans-serif}
.preview-print{width:min(920px,96vw);max-height:94dvh;overflow:auto;padding:12px;border:0;border-radius:8px;background:#dfe5e6}.preview-print iframe{display:block;max-width:none;margin:12px auto 0;border:0;background:#fff}
</style>
</head>`)
  .replace(/<body([^>]*)>/, `<body$1>\n<div id="preview-load" role="status"><img src="img/mark.png" alt=""><h1>طب یار</h1><p>پیش‌نمایش برنامه با اطلاعات نمونه در حال آماده شدن است.<br>همه چیز را امتحان کنید؛ با بستن صفحه چیزی ذخیره نمی‌شود.</p><progress max="1" value="0" aria-label="پیشرفت"></progress></div>\n<div class="preview-tag">اطلاعات نمونه</div>\n<script>window.PREVIEW=${JSON.stringify({ at: Date.now(), version, app: size('app.txt'), demo: size('demo.txt') })}</script>\n<script src="wasm_exec.js"></script>\n<script src="preview.js"></script>`));
JS
du -sh "$out"
