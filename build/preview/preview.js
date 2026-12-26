// Runs before app.js in the online preview: starts the program (WebAssembly) and answers the app's requests from it.
(() => {
  const real = window.fetch.bind(window), files = window.PREVIEW;
  const shift = Date.now() - files.at; // the sample shop always "is" at the moment its data ends
  const RealDate = Date;
  window.Date = class extends RealDate { constructor(...a) { a.length ? super(...a) : super(RealDate.now() - shift); } static now() { return RealDate.now() - shift; } };

  const cover = document.getElementById('preview-load'), bar = cover.querySelector('progress'), text = cover.querySelector('p');
  async function download(name, size, from, to) {
    const res = await real(name);
    if (!res.ok) throw new Error(`${name}: ${res.status}`);
    const parts = [], reader = res.body.getReader();
    for (let got = 0; ;) {
      const { done, value } = await reader.read();
      if (done) break;
      parts.push(value); got += value.length;
      bar.value = from + (to - from) * Math.min(1, got / size);
    }
    // base64 text, because the page's host serves no binary files
    const plain = atob(await new Blob(parts).text()), bytes = new Uint8Array(plain.length);
    for (let i = 0; i < plain.length; i++) bytes[i] = plain.charCodeAt(i);
    return new Response(new Blob([bytes]).stream().pipeThrough(new DecompressionStream('gzip')));
  }

  const started = (async () => {
    const [program, data] = await Promise.all([download('app.txt', files.app, 0, 0.9), download('demo.txt', files.demo, 0.9, 1)]);
    text.textContent = 'برنامه در حال باز شدن است…';
    const go = new Go(), ready = new Promise(done => { window.tebyarReady = done; });
    const { instance } = await WebAssembly.instantiate(await program.arrayBuffer(), go.importObject);
    go.run(instance);
    await ready;
    await window.tebyarOpen(new Uint8Array(await data.arrayBuffer()), files.version);
    const [, , answer] = await window.tebyarRequest('POST', '/api/login', { 'Content-Type': 'application/json' }, new TextEncoder().encode(JSON.stringify({ username: 'admin', password: 'secret1' })));
    sessionStorage.setItem('token', JSON.parse(new TextDecoder().decode(answer)).token);
    cover.remove();
  })();
  started.catch(e => { console.error(e); bar.hidden = true; text.textContent = 'پیش‌نمایش در این مرورگر باز نشد. با نسخهٔ تازهٔ کروم یا سافاری امتحان کنید.'; });
  window.previewStarted = started;

  window.fetch = async (input, o = {}) => {
    if (typeof input !== 'string' || !input.startsWith('/api/')) return real(input, o);
    if (input === '/api/update/check') return Response.json({ error: 'به‌روزرسانی فقط در برنامهٔ اصلی روی ویندوز کار می‌کند، نه در این پیش‌نمایش.' }, { status: 400 });
    await started;
    const body = o.body === undefined || o.body === null ? new Uint8Array() : new Uint8Array(await new Response(o.body).arrayBuffer());
    const [status, headers, answer] = await window.tebyarRequest(o.method ?? 'GET', input, o.headers ?? {}, body);
    return new Response(answer, { status, headers });
  };

  const note = message => { const el = document.createElement('div'); el.className = 'preview-note'; el.setAttribute('role', 'status'); el.textContent = message; document.body.append(el); setTimeout(() => el.remove(), 5000); };
  document.addEventListener('click', e => {
    if (!e.target.closest?.('a[download]')) return;
    e.preventDefault(); note('ذخیرهٔ فایل فقط در برنامهٔ اصلی کار می‌کند.');
  }, true);
  // A page here cannot print, so the printed page is shown instead.
  new MutationObserver(list => {
    for (const f of list.flatMap(m => [...m.addedNodes])) {
      if (f.id !== 'print-frame') continue;
      f.contentWindow.print = () => {
        const box = document.createElement('dialog'), close = document.createElement('button');
        box.className = 'preview-print'; close.textContent = 'بستن پیش‌نمایش چاپ'; close.className = 'btn primary'; close.onclick = () => box.close();
        const copy = document.createElement('iframe');
        copy.title = 'پیش‌نمایش چاپ'; box.append(close, copy); document.body.append(box); box.onclose = () => box.remove(); box.showModal();
        const to = copy.contentDocument;
        to.replaceChild(to.importNode(f.contentDocument.documentElement, true), to.documentElement);
        copy.style.height = `${f.contentDocument.body.scrollHeight + 60}px`; copy.style.width = f.style.width;
        copy.style.zoom = Math.min(1, (box.clientWidth - 24) / copy.offsetWidth);
      };
    }
  }).observe(document.documentElement, { childList: true, subtree: true });
})();
