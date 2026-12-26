import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync, readdirSync, existsSync } from 'node:fs';
import { state, jalali, fmt, amountInWords, norm, parseScaled, scaledText, csvText, plainValue, code128 } from './ui/format.js';

const plain = s => s.replace('\u200e', '');

test('jalali: known dates both ways', () => {
  for (const [iso, y, m, d] of [
    ['2026-12-26', 1405, 10, 5], ['2024-03-20', 1403, 1, 1], ['2025-03-20', 1403, 12, 30], ['2025-03-21', 1404, 1, 1],
    ['1979-02-11', 1357, 11, 22], ['2017-03-20', 1395, 12, 30], ['2000-01-01', 1378, 10, 11], ['2029-03-20', 1408, 1, 1],
  ]) {
    assert.equal(jalali.toISO(y, m, d), iso);
    assert.deepEqual([...jalali.fromISO(iso)], [y, m, d]);
  }
  assert.equal(jalali.fromISO('2026-02-30'), null);
  assert.equal(jalali.fromISO(''), null);
});

test('jalali: every day of 1390-1450 round trips and follows the day before', () => {
  let prev = jalali.toISO(1389, 12, jalali.monthLength(1389, 12));
  for (let y = 1390; y <= 1450; y++) for (let m = 1; m <= 12; m++) for (let d = 1; d <= jalali.monthLength(y, m); d++) {
    const iso = jalali.toISO(y, m, d);
    assert.equal(iso, jalali.addDays(prev, 1));
    assert.deepEqual([...jalali.fromISO(iso)], [y, m, d]);
    prev = iso;
  }
});

test('jalali: leap years 1390-1450', () => {
  const leap = [];
  for (let y = 1390; y <= 1450; y++) if (jalali.isLeap(y)) leap.push(y);
  assert.deepEqual(leap, [1391, 1395, 1399, 1403, 1408, 1412, 1416, 1420, 1424, 1428, 1432, 1436, 1441, 1445, 1449]);
});

test('jalali: ranges, months, typed text', () => {
  assert.deepEqual(jalali.monthRange(1403, 12), ['2025-02-19', '2025-03-20']);
  assert.equal(jalali.addMonths(jalali.toISO(1404, 6, 31), 6), jalali.toISO(1404, 12, 29));
  assert.equal(jalali.weekday('2026-12-26'), 0);
  const [y, m] = jalali.fromISO(jalali.today());
  for (const t of ['1405/10/05', '۱۴۰۵/۱۰/۰۵', '٠٥/١٠/٠٥', '14051005', '1405-10-5', '2026-12-26']) assert.equal(jalali.parse(t), '2026-12-26', t);
  assert.equal(jalali.parse('05'), jalali.toISO(y, m, 5));
  assert.equal(jalali.parse('10/05'), jalali.toISO(y, 10, 5));
  for (const t of ['', 'abc', '1405/13/01', '1404/12/30', '1405/07/31', '2026-02-30', '32']) assert.equal(jalali.parse(t), null, t);
});

test('fmt', () => {
  state.settings = { currency: 'toman' };
  assert.equal(fmt.money(12500000), '1,250,000');
  assert.equal(fmt.money(12505), '1,250.5');
  assert.equal(plain(fmt.money(-12500)), '−1,250');
  assert.equal(fmt.money(0, { unit: true }), '0 تومان');
  assert.equal(fmt.money(null), '');
  state.settings.decimals = '0';
  assert.equal(fmt.money(12505), '1,251');
  assert.equal(fmt.money(-4), '0');
  state.settings = { currency: 'rial' };
  assert.equal(fmt.money(12505, { unit: true }), '12,505 ریال');
  assert.equal(fmt.qty(1500), '1.5');
  assert.equal(fmt.qty(12000000), '12,000');
  assert.equal(plain(fmt.qty(-5)), '−0.005');
  assert.equal(fmt.percent(1000), '10٪');
  assert.equal(fmt.percent(950), '9.5٪');
  assert.equal(fmt.date('2026-12-26'), '1405/10/05');
  assert.equal(fmt.dateTime('2026-12-26 14:30:11'), '1405/10/05 14:30');
  assert.equal(fmt.date(''), '');
  state.settings = { ...state.settings, date_format: 'jalali_text' };
  assert.equal(fmt.date('2026-12-26'), '\u20675 دی 1405\u2069');
  assert.equal(jalali.text('2026-12-26'), '1405/10/05');
  assert.equal(plainValue('2026-12-26 14:30:11', 'datetime'), '1405/10/05 14:30');
  state.settings.date_format = 'jalali';
  assert.equal(fmt.dateLong('2026-12-26'), 'شنبه 5 دی 1405');
});

test('typed numbers are exact', () => {
  assert.equal(parseScaled('۱٬۲۵۰٫۵', 1), 12505);
  assert.equal(parseScaled('1,250', 1), 12500);
  assert.equal(parseScaled('0.29', 2), 29);
  assert.equal(parseScaled('.5', 3), 500);
  assert.equal(parseScaled('-3', 0), -3);
  assert.equal(parseScaled('0', 1), 0);
  assert.equal(parseScaled('', 1), null);
  assert.equal(parseScaled('.', 1), null);
  assert.equal(scaledText(12505, 1), '1,250.5');
  assert.equal(scaledText(null, 1), '');
});

test('amountInWords', () => {
  state.settings = { currency: 'toman' };
  assert.equal(amountInWords(12500000), 'یک میلیون و دویست و پنجاه هزار تومان');
  assert.equal(amountInWords(0), 'صفر تومان');
  assert.equal(amountInWords(12345), 'یک هزار و دویست و سی و چهار تومان و پنج ریال');
  assert.equal(amountInWords(-190), 'منفی نوزده تومان');
  assert.equal(amountInWords(7), 'هفت ریال');
  state.settings = { currency: 'rial' };
  assert.equal(amountInWords(1000000101), 'یک میلیارد و یکصد و یک ریال');
});

test('norm', () => {
  assert.equal(norm(' كيف  پزشكي ۱۲٣ ABC '), 'کیف پزشکی 123 ABC');
  assert.equal(norm('سه\u200cراهی'), 'سه راهی');
  assert.equal(norm(null), '');
});

test('csv: display units, quoting, no formulas', () => {
  state.settings = { currency: 'toman' };
  const text = csvText([{ label: 'نام' }, { label: 'مبلغ', type: 'money' }, { label: 'تاریخ', type: 'date' }, { label: 'تلفن' }],
    [['=1+1', 12500, '2026-12-26', '+98912'], ['a,"b"', -500, '', null]]);
  assert.equal(text, '\ufeffنام,مبلغ,تاریخ,تلفن\r\n\'=1+1,1250,1405/10/05,+98912\r\n"a,""b""",-50,,');
});

test('code128: every symbol is 11 modules, checksum of a known code', () => {
  const sum = s => [...s].reduce((a, c) => a + +c, 0);
  assert.equal(sum(code128('PJJ123C')), 11 * 9 + 13);
  assert.equal(code128('PJJ123C'), '2112143131211121331121331232212232112211321313213113212331112'); // read back with zxing
  assert.equal(sum(code128('6260123456789')), 11 * (1 + 6 + 2 + 1) + 13);
  assert.equal(code128('۱۲۳۴'), code128('1234'));
  assert.equal(code128('سلام'), '');
});

test('user guides: links open a page, labels in « » are in the program', () => {
  const web = new URL('./', import.meta.url), read = f => readFileSync(new URL(f, web), 'utf8');
  const files = readdirSync(web, { recursive: true }).filter(f => /\.js$/.test(f) && !/help\.js$/.test(f));
  const program = files.map(read).join('\n');
  for (const file of ['pages/help.js', '../docs/راهنمای-نصب.md']) {
    const text = read(file);
    for (const [, page] of text.matchAll(/\(#\/([a-z-]+)/g)) assert.ok(existsSync(new URL(`pages/${page}.js`, web)), `${file}: صفحه ${page}`);
    for (const [, label] of text.matchAll(/«([^»]*[آ-ی][^»]*)»/g)) assert.ok(program.includes(label), `${file}: «${label}» در برنامه نیست`);
    assert.doesNotMatch(text, /—/, file);
  }
});

test('modules import what they use from ui.js', () => {
  const web = new URL('./', import.meta.url), read = f => readFileSync(new URL(f, web), 'utf8');
  const names = (s, re) => [...s.matchAll(re)].flatMap(m => m[1].split(',').map(x => x.trim().split(' as ').pop())).filter(Boolean);
  for (const f of readdirSync(web, { recursive: true }).filter(f => /^(pages|print)\/.*\.js$/.test(f) || f === 'app.js')) {
    const s = read(f), known = names(s, /import\s*\{([^}]*)\}/g), code = s.replace(/^import.*$|\/\/.*$/gm, '');
    for (const n of names(read('ui.js'), /export \{([^}]*)\}/g)) {
      if (known.includes(n) || !RegExp(`(?<![\\w.'"$-])${n}[(.]`).test(code)) continue;
      assert.match(code, RegExp(`(const|let|function|async)\\s[^;=]*\\b${n}\\b|[({,]\\s*${n}\\s*[,)}=]`), `${f}: ${n}`); // a name of the module's own
    }
  }
});
