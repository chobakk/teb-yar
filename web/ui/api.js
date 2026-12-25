// HTTP and reference data.
import { state, fmt, norm } from './format.js';

export class ApiError extends Error {
  constructor(message, status = 0, data = null) { super(message); this.name = 'ApiError'; this.status = status; this.data = data; }
}
/** A new uuid; make one when a form opens and send it with every try of that save. */
export function newRequestId() {
  const b = crypto.getRandomValues(new Uint8Array(16));
  b[6] = b[6] & 15 | 64; b[8] = b[8] & 63 | 128;
  return [...b].map((x, i) => ([4, 6, 8, 10].includes(i) ? '-' : '') + x.toString(16).padStart(2, '0')).join('');
}

const url = (path, params) => {
  const q = new URLSearchParams(Object.entries(params ?? {}).filter(([, v]) => v !== null && v !== undefined && v !== '')).toString();
  return path + (q ? (path.includes('?') ? '&' : '?') + q : '');
};
let onUnauthorized = () => {};
export const setUnauthorizedHandler = f => { onUnauthorized = f; };

async function request(method, path, { params, body, raw, requestId } = {}) {
  const headers = {}, token = state.token;
  if (token) headers['X-Token'] = token;
  if (method !== 'GET') headers['X-Request-Id'] = requestId ?? newRequestId();
  if (raw) headers['Content-Type'] = raw.type || 'application/octet-stream';
  else if (body !== undefined) headers['Content-Type'] = 'application/json';
  let res;
  try { res = await fetch(url(path, params), { method, headers, body: raw ?? (body === undefined ? undefined : JSON.stringify(body)) }); }
  catch { throw new ApiError('ارتباط با برنامه برقرار نشد. اگر برنامه بسته شده، دوباره آن را باز کنید.'); }
  if (res.ok) return res;
  const data = await res.json().catch(() => null);
  if (res.status === 401 && token) {
    if (token === state.token) onUnauthorized();
    throw new ApiError('زمان ورود شما تمام شده است. دوباره وارد شوید و بعد کار را تکرار کنید.', 401, data);
  }
  throw new ApiError(data?.error || `عملیات انجام نشد (خطای ${res.status}).`, res.status, data);
}
const json = async res => { const t = await res.text(); return t ? JSON.parse(t) : null; };

export function saveBlob(blob, filename) {
  const a = document.createElement('a');
  a.href = URL.createObjectURL(blob); a.download = filename;
  document.body.append(a); a.click(); a.remove();
  setTimeout(() => URL.revokeObjectURL(a.href), 60000);
}
const blobs = new Map();

export const api = {
  get: (path, params) => request('GET', path, { params }).then(json),
  post: (path, body = {}, o) => request('POST', path, { body, ...o }).then(json),
  put: (path, body = {}, o) => request('PUT', path, { body, ...o }).then(json),
  del: (path, params, o) => request('DELETE', path, { params, ...o }).then(json),
  /** Saves the answer as a file. With o.body it is a POST. */
  download: async (path, params, filename, o) => saveBlob(await (await request(o?.body ? 'POST' : 'GET', path, { params, ...o })).blob(), filename),
  /** Sends a File as the raw body; name goes in the query. */
  upload: (path, file, params) => request('POST', path, { raw: file, params: { name: file.name, ...params } }).then(json),
  /** Object URL of an image or file that needs the login header. Kept until logout: stored files never change under the same id. */
  blobUrl(path) {
    if (!blobs.has(path)) blobs.set(path, request('GET', path).then(r => r.blob()).then(b => URL.createObjectURL(b)).catch(e => { blobs.delete(path); throw e; }));
    return blobs.get(path);
  },
};
export function clearBlobs() {
  for (const p of blobs.values()) p.then(URL.revokeObjectURL, () => {});
  blobs.clear();
}

const pending = {};
/** Reference list, loaded once: [{id, name, …}]. After it resolved, state.lookups[name] holds it too. */
export async function lookup(name) {
  if (state.lookups[name]) return state.lookups[name];
  pending[name] ??= api.get(`/api/lookups/${name}`).finally(() => delete pending[name]);
  const mine = pending[name], list = await mine;
  return state.lookups[name] = list ?? [];
}
/** Forgets one list, or all; call it after changing reference data. */
export function clearLookups(name) {
  for (const k of name ? [name] : Object.keys(state.lookups)) delete state.lookups[k];
}

const pick = async (kind, q, params, view) => ((await api.get(`/api/pick/${kind}`, { q: norm(q), limit: 30, ...params })) ?? []).map(r => ({ ...r, label: r.name, sub: view(r) }));
const party = r => [r.code, r.phone, r.balance ? `مانده ${fmt.money(r.balance)}` : ''].filter(Boolean).join(' · ');
/** For pickers: the server rows plus label and sub. o: {warehouse_id, limit}. */
export const searchProducts = (q, o) => pick('products', q, o, r => [r.code, `${fmt.money(r.sale_price, { unit: true })}`, r.is_service ? 'خدمت' : `موجودی ${fmt.qty(r.stock)} ${r.unit_name ?? ''}`].join(' · '));
export const searchCustomers = (q, o) => pick('customers', q, o, party);
export const searchSuppliers = (q, o) => pick('suppliers', q, o, party);

/** Merges saved settings into state.settings and refreshes the shop name in the frame; the settings page calls it after saving. */
export function applySettings(settings) {
  Object.assign(state.settings, settings);
  window.dispatchEvent(new Event('settingschange'));
}
