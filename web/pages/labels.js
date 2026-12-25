import { h, api, can, fmt, state, button, card, pageHead, picker, searchProducts, numberInput, select, checkbox, field, badge, toast, onScan, barcodeSVG, printHTML, emptyState } from '../ui.js';

// Rolls: one label per page. Sheets: A4 divided into a grid.
const SIZES = [
  { value: '50x30', label: 'رول 50 × 30 میلی‌متر', w: 50, h: 30 }, { value: '40x25', label: 'رول 40 × 25 میلی‌متر', w: 40, h: 25 }, { value: '38x25', label: 'رول 38 × 25 میلی‌متر', w: 38, h: 25 }, { value: 'custom', label: 'رول با اندازهٔ دلخواه' },
  { value: 'a4-3x8', label: 'برگ A4، 24 برچسب (3 × 8)', cols: 3, rows: 8 }, { value: 'a4-4x10', label: 'برگ A4، 40 برچسب (4 × 10)', cols: 4, rows: 10 }, { value: 'a4-5x13', label: 'برگ A4، 65 برچسب (5 × 13)', cols: 5, rows: 13 }, { value: 'a4-custom', label: 'برگ A4 با تعداد دلخواه' },
];
const CSS = `
@page { margin: 0 }
.tag { box-sizing: border-box; display: flex; flex-direction: column; align-items: center; justify-content: center; gap: .3mm; overflow: hidden; text-align: center; line-height: 1.25; color: #000; background: #fff; direction: rtl; break-inside: avoid; }
.tag > div { max-width: 100%; }
.tag .t-shop { white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
.tag .t-name { font-weight: 700; display: -webkit-box; -webkit-box-orient: vertical; -webkit-line-clamp: 2; overflow: hidden; }
.tag .t-price { font-weight: 700; white-space: nowrap; }
.tag .t-bars { flex: 1 1 0; min-height: 0; max-height: 14mm; width: 100%; display: flex; justify-content: center; }
.tag .t-bars svg { height: 100%; max-width: none; }
.tag .t-code { direction: ltr; line-height: 1.1; font-family: Tahoma, Arial, sans-serif; letter-spacing: .2mm; }
.tag-roll { break-after: page; } .tag-roll:last-child { break-after: auto; }
.tag-sheet { display: grid; width: 210mm; height: 296.8mm; background: #fff; break-after: page; overflow: hidden; } .tag-sheet:last-child { break-after: auto; }`;
const STORE = 'labels.settings', DOT = 0.125; // mm per dot of a 203 dpi label printer

const saved = () => { try { return JSON.parse(localStorage.getItem(STORE)) ?? {}; } catch { return {}; } };

export default {
  title: 'چاپ بارکد و برچسب',
  async render(el, { query }) {
    const s = { size: '50x30', w: 50, h: 30, cols: 4, rows: 12, skip: 0, shop: true, name: true, price: true, code: true, ...saved(), skip: 0 };
    let items = [];
    const wanted = new Map((query.items ?? '').split(',').filter(Boolean).map(x => x.split(':').map(Number)).map(([id, n]) => [id, n > 0 ? Math.round(n) : 1]));
    if (wanted.size) {
      const { rows } = await api.get('/api/products', { ids: [...wanted.keys()].join(','), limit: 1000 });
      items = rows.map(r => ({ ...r, count: wanted.get(r.id) }));
    }

    // ---------- products ----------
    const list = h('div'), notice = h('div'), preview = h('div'), summary = h('p', { class: 'hint', role: 'status' });
    const add = r => {
      const old = items.find(x => x.id === r.id);
      old ? old.count++ : items.unshift({ ...r, count: 1 });
      draw();
    };
    const search = picker({ search: searchProducts, clearOnPick: true, placeholder: 'نام، کد یا بارکد کالا', 'aria-label': 'افزودن کالا', onpick: r => { if (r) add(r); } });
    const total = () => items.reduce((n, x) => n + x.count, 0);
    function draw() {
      list.replaceChildren(items.length ? h('div', { class: 'table-wrap' }, h('table', { class: 'lines' },
        h('thead', h('tr', h('th', 'کالا'), h('th', 'بارکد'), h('th', 'قیمت'), h('th', 'تعداد برچسب'), h('th', { class: 'row-actions' }))),
        h('tbody', items.map(x => h('tr', h('td', x.name), h('td', x.barcode ? h('span', { class: 'ltr' }, x.barcode) : badge('ندارد', 'warn')), h('td', { class: 'n' }, fmt.money(x.sale_price)),
          h('td', { style: { width: '110px' } }, numberInput({ value: x.count, 'aria-label': `تعداد برچسب ${x.name}`, oninput: e => { x.count = Math.min(5000, Math.max(0, e.target.value ?? 0)); refresh(); } })),
          h('td', { class: 'row-actions' }, button('', { icon: 'trash', ghost: true, danger: true, title: `برداشتن ${x.name}`, onclick: () => { items = items.filter(y => y !== x); draw(); } }))))))) : emptyState('کالاهایی را که برچسب می‌خواهند از کادر بالا اضافه کنید یا بارکدشان را بخوانید.'));
      stockBtn.disabled = clearBtn.disabled = !items.length;
      refresh();
    }
    const stockBtn = button('تعداد = موجودی', { ghost: true, onclick: () => { for (const x of items) x.count = Math.max(0, Math.floor((x.stock ?? 0) / 1000)); draw(); } });
    const clearBtn = button('پاک کردن فهرست', { ghost: true, onclick: () => { items = []; draw(); } });

    async function makeBarcodes() {
      const missing = items.filter(x => !x.barcode && x.count > 0);
      if (!missing.length || !can('products.edit')) return;
      const { rows } = await api.post('/api/products/barcodes', { ids: missing.map(x => x.id) });
      for (const r of rows) items.find(x => x.id === r.id).barcode = r.barcode;
      toast(`برای ${fmt.num(rows.length)} کالا بارکد ساخته شد.`);
      draw();
    }

    // ---------- settings ----------
    const num = (key, min, max) => numberInput({ value: s[key], oninput: e => { const v = e.target.value; if (v >= min && v <= max) { s[key] = v; keep(); } } });
    const keep = () => { localStorage.setItem(STORE, JSON.stringify(s)); refresh(); };
    const size = () => { const p = SIZES.find(x => x.value === s.size) ?? SIZES[0]; return { cols: s.cols, rows: s.rows, w: s.w, h: s.h, ...p, sheet: p.value.startsWith('a4') }; };
    const roll = h('div', { class: 'form' }, field('عرض (میلی‌متر)', num('w', 20, 110)), field('ارتفاع (میلی‌متر)', num('h', 12, 110)));
    const grid = h('div', { class: 'form' }, field('ستون', num('cols', 1, 8)), field('ردیف', num('rows', 1, 25)));
    const skip = field('شروع از برچسب چندم؟', numberInput({ value: 1, oninput: e => { s.skip = Math.max(0, (e.target.value ?? 1) - 1); refresh(); } }), { hint: 'برای برگی که چند برچسب اولش مصرف شده' });
    const what = [['shop', 'نام فروشگاه'], ['name', 'نام کالا'], ['price', 'قیمت'], ['code', 'بارکد']].map(([k, label]) => checkbox(label, { value: s[k], onchange: e => { s[k] = e.target.checked; keep(); } }));

    // ---------- drawing ----------
    function tag(x, w, ht, inner = 1.2) {
      const k = Math.min(1.25, Math.max(0.65, Math.min(ht / 30, w / 42))), mm = n => ({ fontSize: `${(n * k).toFixed(2)}mm` });
      return h('div', { class: 'tag', style: { width: `${w}mm`, height: `${ht}mm`, padding: `${inner}mm` } },
        s.shop && h('div', { class: 't-shop', style: mm(2.4) }, state.settings.shop_name || 'طب یار'),
        s.name && h('div', { class: 't-name', style: mm(3) }, x.name),
        s.price && x.sale_price > 0 && h('div', { class: 't-price', style: mm(3.6) }, fmt.money(x.sale_price, { unit: true })),
        s.code && x.barcode && [h('div', { class: 't-bars' }, bars(x.barcode, w - inner * 2)), h('div', { class: 't-code', style: mm(2.4) }, x.barcode)]);
    }
    /** Bars whose thinnest line is a whole number of printer dots when that fits, so that scanners read them well. */
    function bars(code, width) {
      const svg = barcodeSVG(code, { module: 1, height: 40, text: false }), modules = Number(svg.getAttribute('width'));
      const dots = Math.min(3, Math.floor(width / modules / DOT)), module = dots >= 2 ? dots * DOT : width / modules;
      svg.setAttribute('preserveAspectRatio', 'none');
      svg.removeAttribute('height'); svg.setAttribute('width', `${(modules * module).toFixed(3)}mm`);
      svg.style.width = `${(modules * module).toFixed(3)}mm`;
      if (module < 0.19) svg.dataset.tight = '1';
      return svg;
    }
    const each = limit => { const out = []; for (const x of items) for (let i = 0; i < x.count && out.length < limit; i++) out.push(x); return out; };
    function sheets(z, limit, show = x => x) {
      const per = z.cols * z.rows, first = Math.min(s.skip, per - 1), cells = [...Array(first).fill(null), ...each(limit * per - first)], out = [];
      for (let i = 0; i < Math.max(cells.length, 1) && out.length < limit; i += per) {
        out.push(h('div', { class: 'tag-sheet', style: { gridTemplate: `repeat(${z.rows}, 1fr) / repeat(${z.cols}, 1fr)` } }, cells.slice(i, i + per).map(x => x ? tag(show(x), 210 / z.cols, 296.8 / z.rows, 3) : h('div'))));
      }
      return out;
    }
    const printBtn = button('چاپ', { primary: true, icon: 'print', run: async () => {
      await makeBarcodes();
      const z = size();
      if (z.sheet) await printHTML({ title: 'برچسب کالا', paper: 'a4', css: CSS, body: h('div', sheets(z, 500)) });
      else await printHTML({ title: 'برچسب کالا', paper: 'label', size: `${z.w}mm ${z.h}mm`, css: CSS, body: h('div', each(20000).map(x => { const t = tag(x, z.w, z.h - 0.2); t.classList.add('tag-roll'); return t; })) });
    } });
    function refresh() {
      const z = size(), n = total(), missing = items.filter(x => !x.barcode && x.count > 0).length;
      roll.hidden = s.size !== 'custom'; grid.hidden = s.size !== 'a4-custom'; skip.hidden = !z.sheet;
      printBtn.disabled = !n;
      summary.textContent = n ? `${fmt.num(n)} برچسب${z.sheet ? `، ${fmt.num(Math.ceil((n + Math.min(s.skip, z.cols * z.rows - 1)) / (z.cols * z.rows)))} برگ A4` : ''}` : '';
      // A product that will get its barcode while printing is shown with a stand-in, so that the layout is right.
      const show = x => x.barcode || !can('products.edit') ? x : { ...x, barcode: '20000000' };
      const sample = n ? null : { name: 'نمونهٔ نام کالا', sale_price: 1250000, barcode: '20000011' };
      if (z.sheet) { // A4 is 794 px wide
        const page = n ? sheets(z, 1, show)[0] : h('div', { class: 'tag-sheet', style: { gridTemplate: `repeat(${z.rows}, 1fr) / repeat(${z.cols}, 1fr)` } }, tag(sample, 210 / z.cols, 296.8 / z.rows, 3));
        preview.replaceChildren(h('div', { style: { zoom: 0.35, border: '2px solid var(--line-strong)', width: 'max-content', maxWidth: 'none' } }, page));
      } else {
        const some = sample ? [sample] : items.filter(x => x.count > 0).slice(0, 4);
        preview.replaceChildren(h('div', { class: 'stack', style: { justifyItems: 'center' } }, some.map(x => h('div', { style: { zoom: Math.min(1.5, 270 / (z.w * 3.78)), border: '1px dashed var(--line-strong)' } }, tag(show(x), z.w, z.h)))));
      }
      const tight = s.code && preview.querySelector('[data-tight]');
      notice.replaceChildren(...[
        missing > 0 && h('p', { class: 'hint' }, can('products.edit') ? `${fmt.num(missing)} کالا بارکد ندارد؛ هنگام چاپ برایشان بارکد داخلی ساخته می‌شود.` : `${fmt.num(missing)} کالا بارکد ندارد و بدون بارکد چاپ می‌شود.`),
        tight && h('p', { class: 'field-error' }, 'بارکد برای این اندازهٔ برچسب بلند است و شاید خوانده نشود؛ برچسب بزرگ‌تری انتخاب کنید.')].filter(Boolean));
    }

    el.append(h('style', CSS.replace('@page { margin: 0 }', '')), pageHead('چاپ بارکد و برچسب', { sub: summary, actions: [printBtn] }),
      h('div', { class: 'split' },
        h('div', { class: 'stack' }, h('div', { class: 'toolbar' }, h('div', { style: { flex: '1 1 260px' } }, search), stockBtn, clearBtn), notice, list),
        h('div', { class: 'stack' },
          card('برچسب', h('div', { class: 'stack', style: { gap: '10px' } }, field('اندازه', select(SIZES, { value: s.size, onchange: e => { s.size = e.target.value; keep(); } })), roll, grid, skip, h('div', { class: 'cols', style: { '--min': '120px', gap: '0 12px' } }, what))),
          card('پیش‌نمایش', preview))));
    draw();
    return onScan(async code => {
      try {
        const r = (await searchProducts(code, { limit: 2 }))[0];
        r?.exact ? add(r) : toast(`کالایی با بارکد ${code} پیدا نشد.`, 'error');
      } catch (e) { toast(e.message, 'error'); }
    });
  },
};
