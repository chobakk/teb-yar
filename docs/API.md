# راهنمای API

این API را صفحه‌های خود برنامه و نرم‌افزارهای دیگرِ همین رایانه (با کلید اتصال) به کار می‌برند. برنامه روی `127.0.0.1` گوش می‌دهد و درخواست از رایانه یا سایت دیگر را نمی‌پذیرد: `Host` باید `127.0.0.1` یا `localhost` باشد و `Origin`، اگر فرستاده شود، باید خود برنامه باشد، وگرنه جواب `403` است.

آزمون `TestAPIDocument` در `internal/modules/docs_test.go` فهرست مسیرهای این فایل را با مسیرهای ثبت‌شده در برنامه مقایسه می‌کند. اگر مسیری اضافه، حذف یا دسترسی آن عوض شود، آزمون خطا می‌دهد و ردیفی را که باید اینجا باشد چاپ می‌کند.

## ورود

1. `POST /api/login` با `{"username", "password"}` جواب `{token, user, permissions, settings, must_change_password}` می‌دهد.
2. در همه درخواست‌های بعد، سرآیند `X-Token` با همان `token` فرستاده می‌شود.
3. نشست بعد از `session_minutes` دقیقه بی‌کاری (پیش‌فرض 720) تمام می‌شود و جواب `401` می‌آید.
4. پنج رمز اشتباه پشت سر هم، ورود آن کاربر را پنج دقیقه می‌بندد.

## کلید اتصال برای نرم‌افزار دیگر

کلید را مدیر در «کاربران و دسترسی‌ها»، برگه «کلیدهای اتصال» می‌سازد (یا با `POST /api/api-keys`). کلید فقط یک بار نشان داده می‌شود و در پایگاه داده فقط اثر SHA-256 آن می‌ماند. در هر درخواست، سرآیند `X-Api-Key` به جای `X-Token` فرستاده می‌شود. نشانی پیش‌فرض برنامه `http://127.0.0.1:47800` است. اگر این درگاه گرفته باشد، برنامه درگاه آزاد دیگری برمی‌دارد؛ `GET /api/health` با `"app":"tebyar"` نشان می‌دهد که خود طب یار جواب می‌دهد.

فهرست 10 فاکتور آخر:

```sh
curl -H "X-Api-Key: $TEBYAR_KEY" "http://127.0.0.1:47800/api/sales?limit=10"
```

ثبت یک مشتری در PowerShell. `X-Request-Id` نمی‌گذارد تکرار همان درخواست، دو مشتری بسازد:

```powershell
$h = @{ 'X-Api-Key' = $env:TEBYAR_KEY; 'X-Request-Id' = [guid]::NewGuid().ToString() }
$body = [Text.Encoding]::UTF8.GetBytes((@{ name = 'مشتری سایت'; phone = '09121234567' } | ConvertTo-Json))
Invoke-RestMethod -Method Post -Uri 'http://127.0.0.1:47800/api/customers' -Headers $h -ContentType 'application/json' -Body $body
```

- دسترسی‌ها و شعبه همان دسترسی‌ها و شعبه کاربر کلید است و با تغییر نقش او عوض می‌شود. کسی نمی‌تواند برای کاربری که بیشتر از خودش دسترسی دارد کلید بسازد.
- کلید با `session_minutes` تمام نمی‌شود. با حذف کلید یا غیرفعال شدن کاربر، جواب `401` است. رمز عبور تازه کلید را باطل نمی‌کند.
- این کارها با کلید ممکن نیست و جواب `403` است: همه مسیرهای با دسترسی `users.manage` (کاربر، نقش، نشست، کلید) و `backup.manage` (پشتیبان، بازیابی، به‌روزرسانی)، و `POST /api/me/password` و `POST /api/logout`.
- در تاریخچه، نام کلید در شرح هر کار می‌آید: «… (با کلید «نام»)».
- بازیابی یک پشتیبان، کلیدهای زمان همان پشتیبان را برمی‌گرداند؛ کلیدی را که بعد از آن حذف کرده بودید دوباره حذف کنید.

دسترسی «آزاد» یعنی ورود لازم نیست. دسترسی `a` یا `b` یعنی یکی از آن‌ها کافی است. بعضی فیلدها جدا کنترل می‌شوند: بهای خرید با `products.cost` و سود با `reports.profit` در جواب می‌آید. کاربری که به یک شعبه وصل است، فقط سندهای همان شعبه را می‌بیند.

## واحدها در JSON

| چیز | شکل | نمونه |
|---|---|---|
| مبلغ | عدد صحیح به **ریال** | 125,000 تومان = `1250000` |
| تعداد | عدد صحیح به **هزارم** واحد اصلی | 1.5 متر = `1500` |
| درصد | عدد صحیح به **صدم درصد** | 10٪ = `1000` |
| تاریخ | متن میلادی `YYYY-MM-DD` | `2026-12-26` |
| زمان | متن محلی `YYYY-MM-DD HH:MM:SS` | `2026-12-26 10:00:00` |

نام فیلدها همان نام ستون‌های پایگاه داده است (`docs/DATABASE.md`). تبدیل به تومان و تاریخ شمسی فقط در صفحه‌ها انجام می‌شود.

## فهرست، جزئیات، ویرایش

- فهرست: `limit` (پیش‌فرض 50، حداکثر 5000)، `offset`، `q`، `from`، `to` و فیلترهای همان بخش. جواب معمولاً `{rows, total, sums}` است.
- ویرایش سند: `PUT` با همه فیلدها، `reason` و `version`. اگر `version` فرستاده شود و با نسخه ذخیره‌شده یکی نباشد، یعنی کس دیگری سند را عوض کرده است و ویرایش پذیرفته نمی‌شود.
- ابطال سند: `POST …/void` با `reason`. سند مالی هیچ‌وقت حذف نمی‌شود.

## ثبت دوباره (idempotency)

همه درخواست‌های غیر از `GET` سرآیند `X-Request-Id` دارند: یک uuid که هنگام باز شدن فرم ساخته می‌شود و در همه تلاش‌های همان ذخیره یکی است. جواب موفق با کلید «کاربر، متد، مسیر، شناسه» در `idempotency_keys` می‌ماند. درخواست تکراری کاری انجام نمی‌دهد و همان جواب قبلی را می‌گیرد. درخواست ناموفق ذخیره نمی‌شود و می‌توان آن را با همان شناسه تکرار کرد. مسیرهایی که با `HandleRaw` ثبت شده‌اند (پشتیبان، به‌روزرسانی و پیش‌نمایش‌ها) این حفاظت را ندارند.

هر درخواست در یک تراکنش اجرا می‌شود. با هر خطا، همه تغییرهای آن برمی‌گردد.

## خطا

جواب موفق `200` است. جواب خطا `{"error": "متن فارسی برای کاربر"}` است:

| کد | معنی |
|---|---|
| 400 | ورودی درست نیست یا قانون برنامه اجازه نمی‌دهد؛ متن آن برای کاربر است |
| 401 | وارد نشده، نشست تمام شده یا کلید اتصال درست نیست |
| 403 | دسترسی ندارد، یا سند مال شعبه دیگری است |
| 404 | مورد یا مسیر پیدا نشد |
| 409 | تکراری است، یا مورد در سندهای دیگر استفاده شده است |
| 500 | خطای داخلی؛ جزئیات در `system_logs` است |
| 503 | فایل اطلاعات در دسترس نیست |

## مسیرها

### ورود و پایه

| مسیر | دسترسی | کار |
|---|---|---|
| `GET /api/health` | آزاد | برنامه روشن است و شماره نسخه آن |
| `GET /api/developer` | آزاد | پیام سازنده برای این رایانه: اعلان، به‌روزرسانی لازم، مسدود بودن |
| `POST /api/developer/seen` | هر کاربر واردشده | اعلان سازنده دیده شد (`id`) |
| `POST /api/developer/feedback` | هر کاربر واردشده | فرستادن بازخورد به سازنده (`text`، `contact`)؛ `sent` می‌گوید همان لحظه رسید یا نه |
| `GET /api/setup` | آزاد | آیا راه‌اندازی اول لازم است؟ (`needed`) |
| `POST /api/setup` | آزاد | راه‌اندازی اول: نام فروشگاه، واحد پول و مدیر؛ جواب مثل ورود است |
| `POST /api/login` | آزاد | ورود؛ `token`، کاربر، دسترسی‌ها و تنظیمات را می‌دهد |
| `GET /api/me` | هر کاربر واردشده | کاربر واردشده، دسترسی‌ها و تنظیمات عمومی |
| `POST /api/logout` | هر کاربر واردشده | خروج و بستن همین نشست |
| `POST /api/me/password` | هر کاربر واردشده | تغییر رمز خود کاربر (`old`، `new`)؛ نشست‌های دیگر او بسته می‌شود |
| `GET /api/lookups/{name}` | هر کاربر واردشده | فهرست مرجع برای کادرهای انتخاب: `warehouses`، `cashboxes`، `banks`، `units`، `categories`، `brands`، `price_levels`، `customer_groups`، `users`، `branches`، `letterheads` (نام، تلفن، نشانی، کد اقتصادی، لوگو و متن پایین چاپ هر شعبه)، `expense_categories`، `payment_methods`، `suppliers`، `accounts` |
| `GET /api/pick/products` | هر کاربر واردشده | جستجوی کالا برای فاکتور (`q`، `warehouse_id`، `limit`)؛ بارکد یا کد دقیق با `exact` برمی‌گردد |
| `GET /api/pick/customers` | هر کاربر واردشده | جستجوی مشتری برای انتخاب، با مانده حساب |
| `GET /api/pick/suppliers` | هر کاربر واردشده | جستجوی تأمین‌کننده برای انتخاب، با مانده حساب |
| `GET /api/search` | هر کاربر واردشده | جستجوی سراسری بالای برنامه؛ فقط بخش‌هایی که کاربر دسترسی دارد |
| `GET /api/history` | هر کاربر واردشده | نسخه‌های قبلی و تاریخچه یک سند (`doc_type`، `doc_id`)؛ دسترسی همان سند یا `audit.view` لازم است |
| `POST /api/export/xlsx` | `export.use` | ساخت فایل اکسل از ستون‌ها و ردیف‌های فرستاده‌شده؛ جواب فایل است |
| `POST /api/import/sheets` | `products.edit` یا `customers.edit` یا `suppliers.edit` | برگه‌های یک فایل اکسل و حدس اینکه هر کدام کالا (`products`)، مشتری (`customer`) یا تأمین‌کننده (`supplier`) است؛ چیزی ذخیره نمی‌شود. خواندن هر برگه با `sheet` در نشانی مسیرهای `import/read` و `party-import` است |
| `POST /api/attachments` | هر کاربر واردشده | پیوست تصویر یا PDF تا 15 مگابایت؛ بدنه خود فایل است و `owner_type`، `owner_id` و `name` در نشانی می‌آید؛ دسترسی صاحب پیوست هم لازم است |
| `GET /api/attachments` | هر کاربر واردشده | فهرست پیوست‌های یک مورد (`owner_type`، `owner_id`) |
| `GET /api/attachments/{id}` | هر کاربر واردشده | خود فایل پیوست |
| `DELETE /api/attachments/{id}` | هر کاربر واردشده | حذف پیوست |

### کالا

| مسیر | دسترسی | کار |
|---|---|---|
| `GET /api/products` | `products.view` | فهرست کالاها با موجودی |
| `GET /api/products/{id}` | `products.view` | همه مشخصات کالا، بارکدها، قیمت‌ها و موجودی انبارها |
| `POST /api/products` | `products.edit` | کالای تازه، با موجودی اولیه در صورت نیاز |
| `PUT /api/products/{id}` | `products.edit` | ویرایش کالا؛ فیلدی که نیاید تغییر نمی‌کند |
| `DELETE /api/products/{id}` | `products.delete` | حذف کالایی که در هیچ سندی نیست |
| `POST /api/products/{id}/active` | `products.edit` | فعال یا غیرفعال کردن کالا |
| `GET /api/products/{id}/prices` | `products.view` | تاریخچه تغییر قیمت |
| `GET /api/products/{id}/purchases` | `purchases.view` | ردیف‌های خرید این کالا |
| `GET /api/products/{id}/sales` | `sales.view` | ردیف‌های فروش این کالا |
| `POST /api/products/barcodes` | `products.edit` | ساخت بارکد داخلی برای کالاهای بی‌بارکد (`ids`) |
| `POST /api/products/bulk-price` | `products.edit` | تغییر گروهی قیمت |
| `GET /api/products/import/template` | `products.edit` | فایل نمونه اکسل برای ورود کالا |
| `POST /api/products/import` | `products.edit` | ثبت کالاهای فایل اکسل |
| `POST /api/products/bulk-price/preview` | `products.edit` | پیش‌نمایش تغییر گروهی قیمت؛ چیزی ذخیره نمی‌شود |
| `POST /api/products/import/read` | `products.edit` | خواندن فایل اکسل و برگرداندن خانه‌های آن |
| `POST /api/products/import/guess` | `products.edit` | حدس ستون‌ها از روی عنوان آن‌ها |
| `POST /api/products/import/preview` | `products.edit` | نتیجه هر ردیف پیش از ثبت |
| `GET /api/categories` | `products.view` | فهرست دسته کالا |
| `POST /api/categories` | `products.edit` | دسته کالا تازه |
| `PUT /api/categories/{id}` | `products.edit` | ویرایش دسته کالا |
| `DELETE /api/categories/{id}` | `products.delete` | حذف دسته کالا، اگر جایی استفاده نشده باشد |
| `GET /api/brands` | `products.view` | فهرست برند |
| `POST /api/brands` | `products.edit` | برند تازه |
| `PUT /api/brands/{id}` | `products.edit` | ویرایش برند |
| `DELETE /api/brands/{id}` | `products.delete` | حذف برند، اگر جایی استفاده نشده باشد |
| `GET /api/units` | `products.view` | فهرست واحد کالا |
| `POST /api/units` | `products.edit` | واحد کالا تازه |
| `PUT /api/units/{id}` | `products.edit` | ویرایش واحد کالا |
| `DELETE /api/units/{id}` | `products.delete` | حذف واحد کالا، اگر جایی استفاده نشده باشد |
| `GET /api/price-levels` | `products.view` | فهرست سطح قیمت |
| `POST /api/price-levels` | `products.edit` | سطح قیمت تازه |
| `PUT /api/price-levels/{id}` | `products.edit` | ویرایش سطح قیمت |
| `DELETE /api/price-levels/{id}` | `products.delete` | حذف سطح قیمت، اگر جایی استفاده نشده باشد |
| `GET /api/discount-rules` | `products.view` | فهرست تخفیف‌های خودکار؛ `used` یعنی با آن فاکتور ثبت شده است |
| `POST /api/discount-rules` | `products.edit` | تخفیف خودکار تازه؛ `kind` یکی از `percent` (با `discount_rate`)، `amount` (ریال از هر واحد اصلی) و `free` (با `buy_qty` و `free_qty`) است |
| `PUT /api/discount-rules/{id}` | `products.edit` | ویرایش، خاموش یا روشن کردن (`active`) تخفیف خودکار |
| `DELETE /api/discount-rules/{id}` | `products.delete` | حذف تخفیف خودکار، اگر هیچ فاکتوری با آن ثبت نشده باشد |

### انبار

| مسیر | دسترسی | کار |
|---|---|---|
| `GET /api/stock` | `stock.view` یا `reports.view` | موجودی کالاها، امروز یا در یک تاریخ |
| `GET /api/stock/summary` | `stock.view` یا `reports.view` | جمع موجودی هر انبار |
| `GET /api/stock/kardex` | `stock.view` یا `reports.view` | کاردکس یک کالا |
| `GET /api/stock/movements` | `stock.view` یا `reports.view` | همه گردش‌های انبار |
| `GET /api/stock/turnover` | `stock.view` یا `reports.view` | موجودی اول، ورود، خروج و آخر دوره |
| `GET /api/stock/stagnant` | `stock.view` یا `reports.view` | کالاهای راکد |
| `GET /api/stock/expiry` | `stock.view` یا `reports.view` | سری‌ها به ترتیب تاریخ انقضا |
| `GET /api/stock/reorder` | `stock.view` یا `reports.view` یا `purchases.view` | کالاهای رو به اتمام و پیشنهاد خرید |
| `GET /api/stock/serials` | `stock.view` یا `reports.view` | جستجوی شماره سریال |
| `GET /api/stock/count-differences` | `stock.view` یا `reports.view` یا `stock.count` | کسری و اضافه انبارگردانی‌های ثبت‌شده |
| `GET /api/stock/warehouses` | `stock.view` یا `stock.docs` | همه انبارها، غیرفعال‌ها هم |
| `GET /api/stock/products/{id}` | `stock.view` یا `stock.docs` یا `stock.count` | موجودی، سری‌ها و سریال‌های یک کالا در یک انبار |
| `GET /api/stock-docs` | `stock.view` یا `stock.docs` | فهرست سند انبار |
| `GET /api/stock-docs/{id}` | `stock.view` یا `stock.docs` | جزئیات یک سند انبار |
| `POST /api/stock-docs` | `stock.docs` | ثبت سند انبار |
| `PUT /api/stock-docs/{id}` | `stock.docs` | ویرایش سند انبار با دلیل؛ سند قبلی برگشت می‌خورد و دوباره ثبت می‌شود |
| `POST /api/stock-docs/{id}/void` | `stock.docs` | ابطال سند انبار با دلیل |
| `GET /api/transfers` | `stock.view` یا `stock.docs` | فهرست انتقال بین انبارها |
| `GET /api/transfers/{id}` | `stock.view` یا `stock.docs` | جزئیات یک انتقال بین انبارها |
| `POST /api/transfers` | `stock.docs` | ثبت انتقال بین انبارها |
| `PUT /api/transfers/{id}` | `stock.docs` | ویرایش انتقال بین انبارها با دلیل؛ سند قبلی برگشت می‌خورد و دوباره ثبت می‌شود |
| `POST /api/transfers/{id}/void` | `stock.docs` | ابطال انتقال بین انبارها با دلیل |
| `GET /api/stock-counts` | `stock.count` یا `stock.view` | فهرست انبارگردانی‌ها |
| `GET /api/stock-counts/{id}` | `stock.count` یا `stock.view` | یک انبارگردانی با ردیف‌ها |
| `POST /api/stock-counts` | `stock.count` | شروع انبارگردانی |
| `PUT /api/stock-counts/{id}` | `stock.count` | ذخیره تعدادهای شمرده‌شده؛ هر ردیف «همین حالا شمرده شد» حساب می‌شود |
| `POST /api/stock-counts/{id}/post` | `stock.count` | ثبت نهایی و اصلاح موجودی |
| `POST /api/stock-counts/{id}/reopen` | `stock.count` | برگرداندن اصلاح‌ها و باز کردن دوباره شمارش |
| `POST /api/stock-counts/{id}/void` | `stock.count` | لغو یا ابطال شمارش |
| `GET /api/consignments` | `stock.view` یا `stock.docs` | فهرست کالای امانی |
| `GET /api/consignments/{id}` | `stock.view` یا `stock.docs` | جزئیات یک کالای امانی |
| `POST /api/consignments` | `stock.docs` | ثبت کالای امانی |
| `PUT /api/consignments/{id}` | `stock.docs` | ویرایش کالای امانی |
| `POST /api/consignments/{id}/return` | `stock.docs` | برگشت همه یا بخشی از کالای امانی |
| `POST /api/consignments/{id}/void` | `stock.docs` | ابطال کالای امانی با دلیل |

### فروش

| مسیر | دسترسی | کار |
|---|---|---|
| `GET /api/sales` | `sales.view` | فهرست فاکتورها؛ فیلترها: `q`، `from`، `to`، `status`، `pay`، `customer_id`، `seller_id`، `branch_id`، `min`، `max` |
| `GET /api/sales/{id}` | `sales.view` | فاکتور با ردیف‌ها، دریافت‌ها، اقساط و مرجوعی‌ها |
| `GET /api/sales/batches` | `sales.create` یا `sales.edit` | سری‌ها و سریال‌های قابل فروش یک کالا |
| `POST /api/sales/quote` | `sales.create` یا `sales.edit` | حساب فاکتور بدون ذخیره؛ با `check` همه خطاها و هشدارهای ثبت هم گفته می‌شود. ردیف بدون `discount` و `discount_rate` تخفیف خودکار می‌گیرد |
| `POST /api/sales` | `sales.create` | ثبت فاکتور یا پیش‌فاکتور (`draft`) |
| `PUT /api/sales/{id}` | `sales.create` یا `sales.edit` | ویرایش فاکتور، یا تبدیل پیش‌فاکتور به فاکتور؛ فاکتور ثبت‌شده `sales.edit` می‌خواهد. ردیفی که با `id` قبلی خود و بدون تغییر بیاید، تخفیف خودکار قبلی‌اش را نگه می‌دارد |
| `POST /api/sales/{id}/void` | `sales.void` یا `sales.create` | ابطال با دلیل؛ `refund` یعنی پول پس داده شد؛ فاکتور ثبت‌شده `sales.void` می‌خواهد |
| `GET /api/sales-returns` | `sales.view` | فهرست مرجوعی فروش |
| `GET /api/sales-returns/{id}` | `sales.view` | جزئیات یک مرجوعی فروش |
| `POST /api/sales-returns` | `sales.return` | ثبت مرجوعی از روی فاکتور؛ `check` فقط حساب می‌کند و `replaces` مرجوعی قبلی را اصلاح می‌کند |
| `POST /api/sales-returns/{id}/void` | `sales.return` | ابطال مرجوعی فروش با دلیل |

### خرید

| مسیر | دسترسی | کار |
|---|---|---|
| `GET /api/purchases` | `purchases.view` | فهرست فاکتور خرید |
| `POST /api/purchases/quote` | `purchases.create` یا `purchases.edit` | حساب خرید بدون ذخیره |
| `GET /api/purchases/prices` | `purchases.view` | مقایسه قیمت خرید یک کالا بین تأمین‌کنندگان |
| `GET /api/purchases/dues` | `purchases.view` | خریدهای پرداخت‌نشده به ترتیب سررسید و جمع هر تأمین‌کننده |
| `GET /api/purchases/credits` | `purchases.view` | بیعانه و بستانکاری ما نزد یک تأمین‌کننده |
| `GET /api/purchases/{id}` | `purchases.view` | جزئیات یک فاکتور خرید |
| `POST /api/purchases` | `purchases.create` | ثبت فاکتور خرید |
| `PUT /api/purchases/{id}` | `purchases.edit` | ویرایش فاکتور خرید با دلیل؛ سند قبلی برگشت می‌خورد و دوباره ثبت می‌شود |
| `POST /api/purchases/{id}/void` | `purchases.void` | ابطال فاکتور خرید با دلیل |
| `POST /api/purchases/{id}/payments` | `purchases.create` یا `purchases.edit` | پرداخت بعدی برای یک خرید |
| `GET /api/purchase-returns` | `purchases.view` | فهرست برگشت از خرید |
| `GET /api/purchase-returns/{id}` | `purchases.view` | جزئیات یک برگشت از خرید |
| `POST /api/purchase-returns/quote` | `purchases.return` | حساب برگشت از خرید بدون ذخیره |
| `POST /api/purchase-returns` | `purchases.return` | ثبت برگشت از خرید |
| `PUT /api/purchase-returns/{id}` | `purchases.return` | ویرایش برگشت از خرید با دلیل؛ سند قبلی برگشت می‌خورد و دوباره ثبت می‌شود |
| `POST /api/purchase-returns/{id}/void` | `purchases.return` | ابطال برگشت از خرید با دلیل |
| `GET /api/purchase-orders` | `purchases.view` | فهرست سفارش خرید |
| `GET /api/purchase-orders/{id}` | `purchases.view` | جزئیات یک سفارش خرید |
| `POST /api/purchase-orders` | `purchases.create` | ثبت سفارش خرید |
| `PUT /api/purchase-orders/{id}` | `purchases.edit` | ویرایش سفارش خرید |
| `POST /api/purchase-orders/{id}/cancel` | `purchases.edit` | لغو سفارش |

### اشخاص

| مسیر | دسترسی | کار |
|---|---|---|
| `GET /api/customers` | `customers.view` | فهرست مشتری با مانده حساب |
| `POST /api/customers` | `customers.edit` | مشتری تازه، با مانده اول در صورت نیاز |
| `GET /api/customers/check` | `customers.view` | هشدار نام، تلفن یا شناسه تکراری هنگام پر کردن فرم |
| `GET /api/customers/{id}` | `customers.view` | صفحه کامل یک مشتری |
| `PUT /api/customers/{id}` | `customers.edit` | ویرایش مشتری؛ فقط فیلدهای فرستاده‌شده عوض می‌شوند |
| `DELETE /api/customers/{id}` | `customers.edit` | حذف مشتری بدون سند |
| `GET /api/customers/{id}/statement` | `customers.view` | صورت‌حساب (`from`، `to`) |
| `POST /api/customers/{id}/notes` | `customers.edit` | یادداشت تازه |
| `GET /api/party-reports/customer/{name}` | `customers.view` یا `reports.view` | گزارش مشتریان: `debtors`، `creditors`، `aging`، `payers`، `inactive`، `birthdays` |
| `POST /api/party-import/customer/read` | `customers.edit` | خواندن فایل اکسل و حدس ستون‌ها؛ چیزی ذخیره نمی‌شود |
| `POST /api/party-import/customer` | `customers.edit` | ثبت ردیف‌های اکسل؛ ردیف خطادار کنار گذاشته می‌شود |
| `GET /api/suppliers` | `suppliers.view` | فهرست تأمین‌کننده با مانده حساب |
| `POST /api/suppliers` | `suppliers.edit` | تأمین‌کننده تازه، با مانده اول در صورت نیاز |
| `GET /api/suppliers/check` | `suppliers.view` | هشدار نام، تلفن یا شناسه تکراری هنگام پر کردن فرم |
| `GET /api/suppliers/{id}` | `suppliers.view` | صفحه کامل یک تأمین‌کننده |
| `PUT /api/suppliers/{id}` | `suppliers.edit` | ویرایش تأمین‌کننده؛ فقط فیلدهای فرستاده‌شده عوض می‌شوند |
| `DELETE /api/suppliers/{id}` | `suppliers.edit` | حذف تأمین‌کننده بدون سند |
| `GET /api/suppliers/{id}/statement` | `suppliers.view` | صورت‌حساب (`from`، `to`) |
| `POST /api/suppliers/{id}/notes` | `suppliers.edit` | یادداشت تازه |
| `GET /api/party-reports/supplier/{name}` | `suppliers.view` یا `reports.view` | گزارش تأمین‌کنندگان: `debtors`، `creditors`، `aging`، `inactive` |
| `POST /api/party-import/supplier/read` | `suppliers.edit` | خواندن فایل اکسل و حدس ستون‌ها؛ چیزی ذخیره نمی‌شود |
| `POST /api/party-import/supplier` | `suppliers.edit` | ثبت ردیف‌های اکسل؛ ردیف خطادار کنار گذاشته می‌شود |
| `GET /api/party-adjustments` | `customers.view` یا `suppliers.view` | فهرست سند بدهکار، بستانکار یا مانده اول |
| `GET /api/party-adjustments/{id}` | `customers.view` یا `suppliers.view` | جزئیات یک سند بدهکار، بستانکار یا مانده اول |
| `POST /api/party-adjustments` | `parties.adjust` | ثبت سند بدهکار، بستانکار یا مانده اول |
| `PUT /api/party-adjustments/{id}` | `parties.adjust` | ویرایش سند بدهکار، بستانکار یا مانده اول با دلیل؛ سند قبلی برگشت می‌خورد و دوباره ثبت می‌شود |
| `POST /api/party-adjustments/{id}/void` | `parties.adjust` | ابطال سند بدهکار، بستانکار یا مانده اول با دلیل |
| `GET /api/customer-groups` | `customers.view` | فهرست گروه مشتری |
| `POST /api/customer-groups` | `customers.edit` | گروه مشتری تازه |
| `PUT /api/customer-groups/{id}` | `customers.edit` | ویرایش گروه مشتری |
| `DELETE /api/customer-groups/{id}` | `customers.edit` | حذف گروه مشتری، اگر جایی استفاده نشده باشد |
| `DELETE /api/party-notes/{id}` | `customers.edit` یا `suppliers.edit` | حذف یادداشت |
| `POST /api/customers/{id}/points` | `customers.edit` | کم یا زیاد کردن دستی امتیاز |
| `GET /api/loyalty` | `customers.view` | رتبه‌بندی باشگاه مشتریان و تنظیمات آن |
| `PUT /api/loyalty/settings` | `settings.manage` | تنظیمات باشگاه مشتریان |

### دریافت و پرداخت

| مسیر | دسترسی | کار |
|---|---|---|
| `GET /api/receipts` | `treasury.view` | فهرست دریافت |
| `POST /api/receipts` | `treasury.create` یا `checks.manage` | ثبت دریافت؛ برای هر روش پرداخت یک سند |
| `GET /api/receipts/{id}` | `treasury.view` | جزئیات یک دریافت |
| `PUT /api/receipts/{id}` | `treasury.edit` | ویرایش دریافت با دلیل؛ سند قبلی برگشت می‌خورد و دوباره ثبت می‌شود |
| `POST /api/receipts/{id}/void` | `treasury.edit` | ابطال دریافت با دلیل |
| `POST /api/receipts/{id}/allocate` | `treasury.edit` | تعیین اینکه این دریافت کدام فاکتورها را تسویه می‌کند |
| `GET /api/payments` | `treasury.view` | فهرست پرداخت |
| `POST /api/payments` | `treasury.create` یا `checks.manage` | ثبت پرداخت؛ برای هر روش پرداخت یک سند |
| `GET /api/payments/{id}` | `treasury.view` | جزئیات یک پرداخت |
| `PUT /api/payments/{id}` | `treasury.edit` | ویرایش پرداخت با دلیل؛ سند قبلی برگشت می‌خورد و دوباره ثبت می‌شود |
| `POST /api/payments/{id}/void` | `treasury.edit` | ابطال پرداخت با دلیل |
| `POST /api/payments/{id}/allocate` | `treasury.edit` | تعیین اینکه این پرداخت کدام فاکتورها را تسویه می‌کند |
| `GET /api/treasury/open-invoices` | `treasury.view` یا `treasury.create` یا `installments.view` | فاکتورهای تسویه‌نشده یک طرف حساب، قدیمی‌ترین اول |
| `GET /api/treasury/tracking` | `treasury.view` یا `treasury.create` یا `expenses.edit` | سندهای دیگری که همین شماره پیگیری را دارند |
| `GET /api/funds` | `treasury.view` یا `treasury.funds` | صندوق‌ها و حساب‌های بانکی با موجودی |
| `POST /api/funds` | `treasury.funds` | صندوق یا حساب بانکی تازه، با موجودی اول |
| `PUT /api/funds/{type}/{id}` | `treasury.funds` | ویرایش؛ `type` یکی از `cashbox` و `bank` است |
| `DELETE /api/funds/{type}/{id}` | `treasury.funds` | حذف؛ اگر استفاده شده باشد فقط غیرفعال می‌شود |
| `GET /api/funds/{type}/{id}/statement` | `treasury.view` | صورت گردش با مانده هر ردیف |
| `GET /api/fund-transfers` | `treasury.view` | فهرست انتقال وجه |
| `POST /api/fund-transfers` | `treasury.create` | ثبت انتقال وجه |
| `PUT /api/fund-transfers/{id}` | `treasury.edit` | ویرایش انتقال وجه با دلیل؛ سند قبلی برگشت می‌خورد و دوباره ثبت می‌شود |
| `POST /api/fund-transfers/{id}/void` | `treasury.edit` | ابطال انتقال وجه با دلیل |
| `GET /api/checks` | `checks.view` | فهرست چک‌ها |
| `GET /api/checks/calendar` | `checks.view` | جمع چک‌های باز در هر روز سررسید |
| `GET /api/checks/{id}` | `checks.view` | یک چک با سابقه آن |
| `PUT /api/checks/{id}` | `checks.manage` | اصلاح نوشته‌های روی چک؛ مبلغ از سند دریافت یا پرداخت عوض می‌شود |
| `POST /api/checks/{id}/event` | `checks.manage` | تغییر وضعیت چک؛ `action` یکی از `deposit`، `clear`، `bounce`، `reopen`، `return`، `revoke` |
| `POST /api/checks/{id}/undo` | `checks.manage` | برگرداندن آخرین تغییر چک |
| `GET /api/expenses` | `expenses.view` | فهرست هزینه |
| `GET /api/expenses/report` | `expenses.view` | جدول هزینه هر دسته در هر ماه یک سال |
| `GET /api/expenses/{id}` | `expenses.view` | جزئیات یک هزینه |
| `POST /api/expenses` | `expenses.edit` | ثبت هزینه، یا چند هزینه با هم در `items` |
| `PUT /api/expenses/{id}` | `expenses.edit` | ویرایش هزینه با دلیل؛ سند قبلی برگشت می‌خورد و دوباره ثبت می‌شود |
| `POST /api/expenses/{id}/void` | `expenses.edit` | ابطال هزینه با دلیل |
| `GET /api/incomes` | `expenses.view` | فهرست درآمد دیگر |
| `GET /api/incomes/report` | `expenses.view` | جدول درآمد هر دسته در هر ماه یک سال |
| `GET /api/incomes/{id}` | `expenses.view` | جزئیات یک درآمد دیگر |
| `POST /api/incomes` | `expenses.edit` | ثبت درآمد، یا چند درآمد با هم در `items` |
| `PUT /api/incomes/{id}` | `expenses.edit` | ویرایش درآمد دیگر با دلیل؛ سند قبلی برگشت می‌خورد و دوباره ثبت می‌شود |
| `POST /api/incomes/{id}/void` | `expenses.edit` | ابطال درآمد دیگر با دلیل |
| `GET /api/expense-categories` | `expenses.view` | فهرست دسته هزینه و درآمد |
| `POST /api/expense-categories` | `expenses.edit` | دسته هزینه و درآمد تازه |
| `PUT /api/expense-categories/{id}` | `expenses.edit` | ویرایش دسته هزینه و درآمد |
| `DELETE /api/expense-categories/{id}` | `expenses.edit` | حذف دسته؛ اگر سند داشته باشد فقط غیرفعال می‌شود |
| `GET /api/shifts` | `shifts.use` یا `shifts.manage` | فهرست شیفت‌ها |
| `GET /api/shifts/current` | `shifts.use` یا `shifts.manage` | صندوق‌های کاربر، موجودی و شیفت باز هر کدام |
| `GET /api/shifts/{id}` | `shifts.use` یا `shifts.manage` | یک شیفت با گردش نقدی آن |
| `POST /api/shifts` | `shifts.use` یا `shifts.manage` | باز کردن شیفت با پول شمرده‌شده |
| `POST /api/shifts/{id}/close` | `shifts.use` یا `shifts.manage` | بستن شیفت با شمارش؛ اختلاف در حسابداری ثبت می‌شود |
| `POST /api/shifts/{id}/reopen` | `shifts.manage` | باز کردن دوباره شیفتی که اشتباه شمرده شده |
| `GET /api/installments` | `installments.view` | فهرست قسط‌ها |
| `GET /api/installments/summary` | `installments.view` | جمع قسط‌های گذشته، امروز و نزدیک |
| `GET /api/installments/sale/{id}` | `installments.view` | برنامه اقساط یک فاکتور با دریافت‌ها |
| `POST /api/installments/pay` | `installments.view` | دریافت یک یا چند قسط یک مشتری |
| `POST /api/installments/payments/{id}/void` | `treasury.edit` | ابطال یک دریافت قسط (`id` شماره داخلی دریافت است) |

### حسابداری

| مسیر | دسترسی | کار |
|---|---|---|
| `GET /api/accounts` | `accounting.view` | درخت حساب‌ها با گردش و مانده |
| `POST /api/accounts` | `accounting.edit` | حساب تازه |
| `PUT /api/accounts/{id}` | `accounting.edit` | ویرایش حساب |
| `DELETE /api/accounts/{id}` | `accounting.edit` | حذف حسابی که حساب اصلی برنامه نیست و جایی استفاده نشده است |
| `GET /api/journal` | `accounting.view` | فهرست سندهای حسابداری |
| `GET /api/journal/{id}` | `accounting.view` | یک سند با ردیف‌ها |
| `POST /api/journal` | `accounting.edit` | سند دستی یا اصلاحی |
| `PUT /api/journal/{id}` | `accounting.edit` | ویرایش سند دستی؛ سند قبلی برگشت می‌خورد |
| `POST /api/journal/{id}/reverse` | `accounting.edit` | برگشت زدن سند دستی |
| `GET /api/books/daily` | `accounting.view` | دفتر روزنامه |
| `GET /api/books/ledger` | `accounting.view` | دفتر کل، معین و تفصیلی |
| `GET /api/books/parties` | `accounting.view` | طرف‌حساب‌های یک حساب، برای دفتر تفصیلی |
| `GET /api/statements/trial` | `accounting.reports` | تراز آزمایشی |
| `GET /api/statements/balance` | `accounting.reports` | ترازنامه |
| `GET /api/statements/income` | `accounting.reports` | سود و زیان |
| `GET /api/statements/cashflow` | `accounting.reports` | جریان وجوه نقد |
| `GET /api/periods` | `accounting.view` یا `accounting.close` | دوره‌های مالی و هشدارهای آن‌ها |
| `POST /api/periods` | `accounting.close` | دوره تازه |
| `PUT /api/periods/{id}` | `accounting.close` | ویرایش دوره |
| `DELETE /api/periods/{id}` | `accounting.close` | حذف دوره‌ای که سند ندارد |
| `GET /api/periods/{id}/checks` | `accounting.close` | بررسی‌های پیش از بستن دوره |
| `POST /api/periods/{id}/close` | `accounting.close` | بستن دوره؛ `accept_warnings` یعنی هشدارها دیده شد |
| `POST /api/periods/{id}/opening` | `accounting.close` | ثبت سند اختتامیه و افتتاحیه |
| `POST /api/periods/{id}/reopen` | `accounting.close` | باز کردن دوره بسته با دلیل |

### گزارش و داشبورد

| مسیر | دسترسی | کار |
|---|---|---|
| `GET /api/reports` | `reports.view` | فهرست گزارش‌ها و فیلترهای هر کدام |
| `GET /api/reports/month` | `reports.profit` | گزارش پایان ماه (`year` و `month` شمسی، `branch_id`) |
| `GET /api/reports/{key}` | `reports.view` | اجرای یک گزارش؛ کلیدها در جواب `GET /api/reports` هستند |
| `GET /api/dashboard` | `dashboard.view` | عددهای داشبورد |
| `GET /api/dashboard/series` | `dashboard.view` | نمودارهای داشبورد |
| `GET /api/notifications` | هر کاربر واردشده | اعلان‌های کاربر؛ هنگام خواندن تازه می‌شوند |
| `POST /api/notifications/{id}/dismiss` | هر کاربر واردشده | برداشتن یک اعلان |

### کاربران و تنظیمات

| مسیر | دسترسی | کار |
|---|---|---|
| `GET /api/users` | `users.manage` | کاربران با نقش و وضعیت |
| `POST /api/users` | `users.manage` | کاربر تازه؛ در اولین ورود رمزش را عوض می‌کند |
| `PUT /api/users/{id}` | `users.manage` | ویرایش، فعال یا غیرفعال کردن کاربر |
| `POST /api/users/{id}/password` | `users.manage` | رمز تازه برای یک کاربر |
| `GET /api/sessions` | `users.manage` | نشست‌های باز |
| `DELETE /api/sessions/{id}` | `users.manage` | بستن نشست یک کاربر |
| `GET /api/api-keys` | `users.manage` | کلیدهای اتصال با کاربر و آخرین استفاده؛ خود کلید در جواب نیست |
| `POST /api/api-keys` | `users.manage` | کلید تازه (`name`، `user_id`)؛ `key` فقط در همین جواب می‌آید |
| `DELETE /api/api-keys/{id}` | `users.manage` | حذف کلید؛ همان لحظه از کار می‌افتد |
| `GET /api/roles` | `users.manage` | نقش‌ها و فهرست همه دسترسی‌ها |
| `POST /api/roles` | `users.manage` | نقش تازه |
| `PUT /api/roles/{id}` | `users.manage` | ویرایش نقش |
| `DELETE /api/roles/{id}` | `users.manage` | حذف نقشی که ساخته شماست و کاربری ندارد |
| `GET /api/settings` | `settings.manage` | همه تنظیمات و فهرست شروع کار |
| `PUT /api/settings` | `settings.manage` | ذخیره تنظیمات؛ فقط کلیدهای فرستاده‌شده عوض می‌شوند |
| `GET /api/settings/number-preview` | `settings.manage` | شماره بعدی با یک الگو (`doc`، `pattern`) |
| `GET /api/settings/payment-methods` | `settings.manage` | روش‌های پرداخت |
| `PUT /api/settings/payment-methods/{key}` | `settings.manage` | روشن یا خاموش کردن یک روش پرداخت |
| `GET /api/settings/printers` | `settings.manage` | نام چاپگرهای نصب‌شده در ویندوز |
| `POST /api/settings/test-drawer` | `settings.manage` | باز کردن آزمایشی کشوی پول (`printer`) |
| `GET /api/settings/branches` | `branches.manage` | شعبه‌ها |
| `GET /api/settings/warehouses` | `branches.manage` | انبارها |
| `POST /api/settings/warehouses` | `branches.manage` | انبار تازه |
| `PUT /api/settings/warehouses/{id}` | `branches.manage` | ویرایش انبار |
| `POST /api/settings/branches` | `branches.manage` | شعبه تازه؛ `shop_name`، `economic_code`، `logo_attachment_id` و `print_footer` مشخصات چاپ همان شعبه است و خالی یعنی مشخصات فروشگاه |
| `PUT /api/settings/branches/{id}` | `branches.manage` | ویرایش شعبه |

### پشتیبان، به‌روزرسانی و تاریخچه

| مسیر | دسترسی | کار |
|---|---|---|
| `GET /api/backup` | `backup.manage` | وضعیت پشتیبان‌گیری، پوشه‌ها و فایل‌ها |
| `POST /api/backup` | `backup.manage` | گرفتن پشتیبان؛ `dir` پوشه دیگری را می‌گوید |
| `PUT /api/backup/settings` | `backup.manage` | پوشه‌ها، پشتیبان خودکار و تنظیمات به‌روزرسانی |
| `POST /api/backup/pick-folder` | `backup.manage` | باز کردن پنجره انتخاب پوشه ویندوز |
| `POST /api/backup/open-folder` | `backup.manage` | باز کردن پوشه پشتیبان در ویندوز |
| `POST /api/backup/check` | `backup.manage` | بررسی کامل سلامت یک فایل (`path`) |
| `POST /api/backup/upload` | `backup.manage` | فرستادن فایل پشتیبان به برنامه؛ مسیر موقت آن برمی‌گردد |
| `POST /api/backup/restore` | `backup.manage` | بازیابی (`path` و `confirm` برابر «بازیابی»)؛ اول از اطلاعات فعلی نسخه گرفته می‌شود |
| `GET /api/data-health` | `backup.manage` | بررسی توازن حساب‌ها، سلامت فایل و ارتباط سندها |
| `GET /api/update` | `backup.manage` | نسخه فعلی و مرحله به‌روزرسانی |
| `POST /api/update/check` | `backup.manage` | پرسیدن آخرین نسخه از GitHub |
| `POST /api/update/download` | `backup.manage` | شروع دریافت نسخه تازه |
| `POST /api/update/cancel` | `backup.manage` | لغو دریافت |
| `POST /api/update/apply` | `backup.manage` | نصب نسخه دریافت‌شده و اجرای دوباره برنامه |
| `POST /api/update/upload` | `backup.manage` | فرستادن فایل `TebYar.exe` به برنامه |
| `POST /api/update/file` | `backup.manage` | نصب از یک فایل (`path`) |
| `GET /api/audit` | `audit.view` | تاریخچه فعالیت‌ها |
| `GET /api/audit/filters` | `audit.view` | گزینه‌های فیلتر تاریخچه |
| `GET /api/audit/{id}` | `audit.view` | یک فعالیت با حالت قبل و بعد |
| `GET /api/logs` | `audit.view` | گزارش فنی برنامه |
