# قرارداد فنی / Engineering contract

Teb Yar (طب یار): Persian RTL Windows desktop app for a medical-equipment shop. Ships as ONE `TebYar.exe` plus ONE `TebYar.db`. No installer, no internet needed.
Go backend (pure Go, no cgo, `modernc.org/sqlite`) serves an embedded UI on 127.0.0.1 into a WebView2 window. The UI is plain ES modules, no build step, no npm, no framework, no CDN.

## Layout
- `cmd/tebyar` main program. `internal/core` shared engine (db, auth, ledger, stock, money, http). `internal/<module>` one Go package per module, exposing `func Register(a *core.App)`.
- `web/ui.js` UI kit, `web/app.js` shell/router/menu, `web/style.css`, `web/pages/<name>.js` one file per page. All embedded with go:embed.

## Values on the wire (JSON)
- Money: integer **rial**. The UI converts to/from the display currency (تومان by default) only in `fmt.money` / money inputs.
- Quantity: integer **thousandths** of the base unit. Rate: integer **basis points** (10% = 1000).
- Dates: `"YYYY-MM-DD"` Gregorian strings; the UI shows and edits Jalali. Timestamps `"YYYY-MM-DD HH:MM:SS"` local.
- Field names are snake_case and equal to the SQL column names.

## HTTP
- All API paths start with `/api/`. Auth header `X-Token`. Writes also send `X-Request-Id` (uuid, made once per form opening) so a double submit is stored once.
- Success: 200 + JSON body. Failure: 4xx/5xx + `{"error":"<Persian message for the user>"}`. 401 = not logged in.

## UI kit (`web/ui.js`) named exports
- `h(tag, props, ...children)` creates DOM (props: `class`, `style`, `onclick`…, attributes; children: nodes, strings, arrays, null). Text is always text, never markup.
- `api.get(path, params)`, `api.post(path, body, {requestId})`, `api.put`, `api.del` → parsed JSON; on failure throws `ApiError` with Persian `.message`. `api.download(path, params, filename)`, `api.upload(path, File)`, `api.blobUrl(path)` (authorised image/file as object URL).
- `newRequestId()`, `state` = `{user, permissions:Set, settings, lookups}`, `can(permission)`.
- `fmt.money(rial, {unit:false})`, `fmt.qty(thousandths)`, `fmt.percent(bp)`, `fmt.date(iso)`, `fmt.dateTime(ts)`, `fmt.num(n)`; `jalali.toISO(jy,jm,jd)`, `jalali.fromISO(iso)`, `jalali.monthRange(jy,jm)` → `[isoFrom, isoTo]`, `jalali.today()` (ISO), `jalali.monthName(m)`; `amountInWords(rial)`; `norm(text)` (Arabic ي/ك to Persian, digits to Latin).
- Fields (each returns an element with `.value` get/set and fires `change`): `moneyInput(o)` value rial|null, `qtyInput(o)` thousandths, `percentInput(o)` bp, `dateInput(o)` ISO, `textInput(o)`, `textArea(o)`, `select(options:[{value,label}], o)`, `checkbox(label, o)`, `picker({search: async q => [{id,label,sub}], onpick, placeholder, value})` autocomplete with keyboard. `field(label, input, {hint, required, span})`.
- `form(fields, {columns})` where fields = `[{name,label,type,required,options,span,hint,value,visible(values)}]`, type in text,textarea,money,qty,percent,date,select,checkbox,picker,password,number,custom → element with `.values()`, `.set(obj)`, `.validate()` (marks errors, returns bool).
- `dataTable({columns:[{key,label,type:'text|money|qty|date|datetime|percent|num|badge|node', render(row), width, sum:true, sortable}], rows | load: async(params)=>({rows,total,sums}), pageSize, onrow, actions:[{label,icon,run(row),show(row),danger}], empty, title, exportName, toolbar:[nodes]})` → element with `.reload()`, `.setRows()`. Has built-in sort, footer sums, Excel/CSV export, and print.
- `modal({title, body, width, actions:[{label, primary, danger, run: async close=>{}}]})` → `{close}`; `confirmBox(text, {danger, reason:true})` → Promise<false|{reason}>; `toast(text, 'ok'|'error'|'info')`; `busy(button, async fn)` disables while running and toasts errors.
- `tabs([{key,label,render(el)}])`, `card(title, ...children)`, `statTile({label,value,sub,tone})`, `badge(text, tone)` tone ok|warn|bad|info|muted, `toolbar(...)`, `pageHead(title, {sub, actions})`, `emptyState(text, action)`, `filterBar(fields, onchange)`, `dateRange({value:'today|week|month|year|custom', onchange})` → value `{from,to}`.
- Charts (SVG, no library): `barChart({labels, series:[{name,values}], format, height})`, `lineChart(same)`, `donut(items)`.
- `icon(name, size)` inline stroke SVG. `barcodeSVG(text, {height})` Code 128.
- `printHTML({title, body:Node, paper:'a4'|'a5'|'thermal80'|'thermal58'|'label', css})` prints through a hidden iframe. `printHeader()` shop logo/name/contact block. `exportXLSX(name, columns, rows)`, `exportCSV(...)`.
- `attachmentsBox(ownerType, ownerId, {readonly})` uploads, lists, previews and deletes files. `historyBox(docType, docId)` shows versions and audit trail.
- `lookup(name)` cached reference lists: warehouses, cashboxes, banks, units, categories, brands, price_levels, customer_groups, users, branches, expense_categories, payment_methods, suppliers, accounts; `clearLookups()`.
- `searchProducts(q)`, `searchCustomers(q)`, `searchSuppliers(q)` for pickers. `paymentEditor({total, partyType, direction:'in'|'out', allowCredit})` → rows of method+fund+amount+tracking/check fields; `.value` = `[{method,fund_type,fund_id,amount,tracking_no,check:{…}}]`, `.remaining`.

## Page module
```js
export default { title: 'فاکتور فروش', async render(el, params) { … } }   // params: from #/sales/12?x=1 → {id:'12', path:['12'], query:{x:'1'}}
```
`go('#/sales/12')` navigates. Pages must leave no timers or global listeners behind (return a cleanup function from render if needed).

## Rules for documents
- Nothing financial is ever deleted. Void and edit go through `core.ReverseDoc` (stock, cash and ledger reversed together), then an edit posts again under the same document id with `version+1`; the previous state is saved in `document_versions`.
- Every write handler runs in one database transaction. Any error rolls all of it back.
- `go vet` clean, table tests for money and stock logic, comments only for the non-obvious.

## Backend module cookbook (`internal/core`)
Read `core/http.go`, `ledger.go`, `stock.go`, `money.go`, `books.go` before writing a module; use them, do not write to their tables directly.
- Routes: `a.Handle("POST /api/sales", "sales.create", func(c *core.Ctx) (any, error) {…})`. GET is rolled back at the end; other methods commit when err is nil. **One connection only: never call `App.Do` or use another DB handle inside a handler.** `HandleRaw` = no transaction, for slow work.
- `c.Bind(&in)`, `c.Q`, `c.QInt`, `c.ID()`, `c.Page()`, `c.Today()`, `c.Stamp()`, `c.Can`, `c.Need`, `c.BranchSQL(col)` + `c.CheckBranch(id)` on every query/document that has a branch, `c.Audit(action, entity, id, summary, before, after)`, `c.SaveVersion`, `c.Setting`, `c.Next(seq)`, `c.DocNumber(seq, pattern, date)`, `c.Try` (savepoint).
- `c.Tx.Rows/Row/Int/Str/Insert/Update`. Rows come back as `map[string]any` (int64/string/float64), ready for JSON. SQL values always go through `?`; column names for sorting only from an allow-list.
- Errors for the user: `core.Errf("…")` in simple Persian; anything else becomes a logged 500.
- Ledger: `c.Post(core.Entry{Date, Desc, SourceType, SourceID, BranchID, Lines: []core.Line{core.Dr("ar", x, party), core.Cr("sales", y)}})`. Account keys are in `core/seed.go`.
- Stock: `StockIn` (caller debits `inventory` by the same value), `StockOut` (returns cost; caller credits `inventory` by it), `StockTransfer`, `StockReplaceIn` (edit of an inbound line), all with `SourceType`/`SourceID`. Variance entries are posted by the engine.
- Money: `CreateReceipt`, `CreatePayment`, `UpdateMoney`, `VoidMoney`, `Allocate`, `Remaining`, `MoveCash`, `PartyBalance`, `FundBalance`.
- Source types used as `SourceType` and history/attachment keys: sale, sale_return, purchase, purchase_return, receipt, payment, stock_document, stock_count, transfer, expense, income, fund_transfer, check_event, party_adjustment, journal, shift.
- Lists: `GET /api/x?limit=&offset=&q=&from=&to=…` → `{rows, total, sums}`. Detail: `GET /api/x/{id}`. Edit: `PUT /api/x/{id}` (body carries `reason`, and `version` for a stale-copy check). Void: `POST /api/x/{id}/void {reason}` (reason required).
- Hide cost and profit fields from users without `products.cost` / `reports.profit`, in the API and not only in the page.
- Tests: `coretest.New(t)`, `coretest.Must`, `coretest.Login(t, a, "admin", "secret1")`; every test that changes money or stock ends with `c.CheckBooks()`.
- Run the real app on Linux: `go run ./cmd/tebyar --db /tmp/x.db --demo --port 47811 --web web` then log in as admin / secret1.
