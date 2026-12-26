# پایگاه داده

همه اطلاعات در یک فایل SQLite به نام `TebYar.db` است. ساختار آن در `internal/core/schema.sql` است و تغییرهای بعدی به فهرست `migrations` در `internal/core/db.go` اضافه می‌شود. آزمون `TestDatabaseDocument` در `internal/modules/docs_test.go` خطا می‌دهد اگر جدول، نما یا تریگری اینجا نباشد، یا ستونی که اینجا نام برده شده در جدول نباشد.

## قرارداد مقدارها

- مبلغ: عدد صحیح به ریال. تعداد: عدد صحیح به هزارم واحد اصلی (1 عدد = 1000). درصد: عدد صحیح به صدم درصد (10٪ = 1000).
- تاریخ سند (`doc_date`): متن میلادی `YYYY-MM-DD`. زمان (`created_at`): متن محلی `YYYY-MM-DD HH:MM:SS`.
- `source_type` و `source_id` می‌گویند یک حرکت انبار، پول یا سند حسابداری از کدام سند آمده است: `sale`، `sale_return`، `purchase`، `purchase_return`، `receipt`، `payment`، `stock_document`، `stock_count`، `transfer`، `expense`، `income`، `fund_transfer`، `check_event`، `party_adjustment`، `journal`، `shift`.
- `application_id` فایل `0x54594231` است و `user_version` شماره نسخه ساختار را نگه می‌دارد. فایل نسخه جدیدتر با برنامه قدیمی باز نمی‌شود.
- `journal_mode` برابر `DELETE` است تا کنار فایل، فایل `-wal` یا `-shm` نماند. کلیدهای خارجی روشن است.

## جدول‌ها

### پایه

| جدول | کار | ستون‌های مهم | وصل به |
|---|---|---|---|
| `system_settings` | تنظیمات برنامه، یک ردیف برای هر کلید | `key`، `value` |  |
| `sequences` | آخرین شماره هر رشته شماره‌گذاری | `name`، `value` |  |
| `branches` | شعبه‌ها، با مشخصات چاپ خودشان؛ خالی یعنی مشخصات فروشگاه از `system_settings` | `name`، `active`، `shop_name`، `economic_code`، `logo_attachment_id`، `print_footer` | `attachments` |

### کاربران و تاریخچه

| جدول | کار | ستون‌های مهم | وصل به |
|---|---|---|---|
| `roles` | نقش‌ها؛ `key` فقط در نقش‌های اصلی پر است | `key`، `name`، `is_system` |  |
| `permissions` | فهرست دسترسی‌ها؛ هنگام باز شدن برنامه از کد تازه می‌شود | `key`، `title`، `section` |  |
| `role_permissions` | دسترسی‌های هر نقش | `role_id`، `permission` | `permissions`، `roles` |
| `users` | کاربران؛ `branch_id` خالی یعنی همه شعبه‌ها | `username`، `password_hash`، `branch_id`، `active`، `must_change_password`، `locked_until` | `branches` |
| `user_roles` | نقش‌های هر کاربر | `user_id`، `role_id` | `roles`، `users` |
| `sessions` | ورودهای باز؛ فقط اثر توکن نگه داشته می‌شود، نه خود آن | `token_hash`، `user_id`، `last_seen` | `users` |
| `api_keys` | کلید اتصال نرم‌افزارهای دیگر؛ فقط اثر کلید نگه داشته می‌شود، نه خود آن | `name`، `key_hash`، `user_id`، `last_used_at` | `users` |
| `audit_logs` | چه کسی، چه وقت، چه کاری کرد؛ فقط اضافه می‌شود | `at`، `user_id`، `action`، `entity`، `entity_id`، `before_json`، `after_json` |  |
| `idempotency_keys` | جواب درخواست‌های ثبت‌شده، برای جلوگیری از ثبت دوباره | `key`، `response` |  |
| `document_versions` | حالت هر سند پیش از هر ویرایش یا ابطال | `doc_type`، `doc_id`، `version`، `snapshot`، `reason` | `doc_type` و `doc_id` |
| `attachments` | فایل‌های پیوست، داخل خود پایگاه داده | `owner_type`، `owner_id`، `mime`، `data` | `owner_type` و `owner_id` نام و شناسه صاحب فایل |
| `notifications` | اعلان‌ها؛ `ref_key` نمی‌گذارد یک اعلان دوبار ساخته شود | `kind`، `ref_key`، `link`، `dismissed_at` |  |

### حسابداری

| جدول | کار | ستون‌های مهم | وصل به |
|---|---|---|---|
| `fiscal_periods` | دوره‌های مالی | `start_date`، `end_date`، `status` |  |
| `accounts` | کدینگ: گروه (1)، کل (2)، معین (3)؛ `sys_key` نام ثابت حساب در کد است | `code`، `level`، `parent_id`، `type`، `nature`، `sys_key` | `accounts` |
| `journal_entries` | سربرگ سند حسابداری | `number`، `entry_date`، `kind`، `source_type`، `source_id`، `reversal_of`، `status` | `branches`، `fiscal_periods`، `journal_entries` |
| `journal_lines` | ردیف‌های سند؛ `party_type` و `party_id` تفصیلی است | `entry_id`، `account_id`، `party_type`، `party_id`، `debit`، `credit` | `accounts`، `journal_entries`، `party_type` و `party_id` |

### کالا

| جدول | کار | ستون‌های مهم | وصل به |
|---|---|---|---|
| `product_categories` | دسته‌ها، به شکل درخت | `name`، `parent_id` | `product_categories` |
| `brands` | برندها | `name` |  |
| `units` | واحدها | `name` |  |
| `price_levels` | سطح‌های قیمت؛ 1 خرده است | `name`، `sort` |  |
| `products` | کالاها و خدمات؛ `sale_price` قیمت خرده است | `code`، `name`، `unit_id`، `purchase_price`، `sale_price`، `min_stock`، `is_service`، `track_serial`، `track_expiry`، `search` | `brands`، `product_categories`، `units` |
| `product_barcodes` | بارکدها؛ هر بارکد فقط مال یک کالاست | `barcode`، `product_id`، `unit_id` | `products`، `units` |
| `product_units` | واحدهای فرعی؛ `factor` هزارم واحد اصلی است | `product_id`، `unit_id`، `factor` | `products`، `units` |
| `product_prices` | قیمت سطح‌های غیر از خرده | `product_id`، `level_id`، `price` | `price_levels`، `products` |
| `price_history` | تاریخچه تغییر قیمت | `product_id`، `field`، `old_price`، `new_price`، `at` | `products` |
| `discount_rules` | تخفیف‌های خودکار؛ وقتی کالا، برند و دسته خالی است برای همه کالاهاست | `name`، `kind`، `discount_rate`، `amount`، `buy_qty`، `free_qty`، `from_date`، `to_date`، `min_qty`، `active` | `brands`، `customer_groups`، `product_categories`، `products` |

### انبار

| جدول | کار | ستون‌های مهم | وصل به |
|---|---|---|---|
| `warehouses` | انبارها | `name`، `branch_id`، `active` | `branches` |
| `stock_movements` | همه ورود و خروج‌ها؛ تنها مرجع موجودی | `doc_date`، `product_id`، `warehouse_id`، `kind`، `qty`، `value`، `source_type`، `source_id`، `reversal_of`، `base_id` | `products`، `stock_movements`، `warehouses` |
| `stock_balances` | جمع جاری تعداد و ارزش هر کالا در هر انبار | `product_id`، `warehouse_id`، `qty`، `value` | `products`، `warehouses` |
| `stock_layers` | یک لایه برای هر ورود: بهای FIFO، سری ساخت و انقضا | `movement_id`، `lot_no`، `expiry_date`، `qty_in`، `qty_left`، `value_left` | `stock_movements` |
| `stock_consumptions` | هر خروج از کدام لایه‌ها برداشته است | `movement_id`، `layer_id`، `qty`، `value` | `stock_layers`، `stock_movements` |
| `product_serials` | شماره‌های سریال و جای هر کدام | `product_id`، `serial`، `warehouse_id`، `status` | `products`، `warehouses` |
| `serial_moves` | سریال‌های هر حرکت انبار | `movement_id`، `serial_id` | `product_serials`، `stock_movements` |
| `stock_documents` | رسید، حواله، اصلاح، ضایعات و موجودی اولیه | `kind`، `number`، `doc_date`، `warehouse_id`، `status`، `version` | `warehouses` |
| `stock_document_items` | ردیف‌های سند انبار | `document_id`، `product_id`، `qty`، `unit_cost`، `value` | `products`، `stock_documents` |
| `stock_counts` | انبارگردانی‌ها | `number`، `warehouse_id`، `status`، `posted_at` | `warehouses` |
| `stock_count_items` | موجودی برنامه و تعداد شمرده‌شده؛ `counted_qty` خالی یعنی شمرده نشده | `count_id`، `product_id`، `system_qty`، `counted_qty`، `diff_value` | `products`، `stock_counts` |
| `transfers` | انتقال بین دو انبار | `number`، `from_warehouse_id`، `to_warehouse_id`، `status` | `warehouses` |
| `transfer_items` | کالاهای انتقال | `transfer_id`، `product_id`، `qty`، `value` | `products`، `transfers` |
| `consignments` | کالای امانی؛ بیرون از موجودی و حساب‌ها | `direction`، `party_type`، `party_id`، `product_id`، `qty`، `returned_qty`، `status` | `products`، `warehouses`، `customers` یا `suppliers` |

### اشخاص

| جدول | کار | ستون‌های مهم | وصل به |
|---|---|---|---|
| `customer_groups` | گروه مشتری با تخفیف و سطح قیمت | `name`، `discount_rate`، `price_level_id` | `price_levels` |
| `customers` | مشتریان؛ `credit_limit` صفر یعنی بدون سقف | `code`، `name`، `phone`، `group_id`، `credit_limit`، `points`، `active` | `customer_groups`، `price_levels` |
| `suppliers` | تأمین‌کنندگان | `code`، `name`، `phone`، `payment_days`، `active` |  |
| `party_notes` | یادداشت‌های مشتری و تأمین‌کننده | `party_type`، `party_id`، `note` | `customers` یا `suppliers` |
| `party_adjustments` | مانده اول و سند بدهکار یا بستانکار | `party_type`، `party_id`، `kind`، `amount`، `status` | `customers` یا `suppliers` |
| `loyalty_points` | گردش امتیاز باشگاه مشتریان | `customer_id`، `points`، `source_type`، `source_id` | `customers` |

### پول

| جدول | کار | ستون‌های مهم | وصل به |
|---|---|---|---|
| `cashboxes` | صندوق‌ها | `name`، `branch_id`، `active` | `branches` |
| `bank_accounts` | حساب‌های بانکی؛ `has_pos` یعنی کارت‌خوان دارد | `name`، `bank_name`، `has_pos`، `active` |  |
| `payment_methods` | روش‌های پرداخت: `cash`، `card`، `transfer`، `check` | `key`، `fund_type`، `active` |  |
| `cash_shifts` | شیفت‌های صندوق | `cashbox_id`، `user_id`، `opening_amount`، `expected_amount`، `counted_amount`، `difference`، `closed_at` | `cashboxes` |
| `cashbox_transactions` | هر جابه‌جایی پول در صندوق و بانک؛ مبلغ علامت دارد | `fund_type`، `fund_id`، `amount`، `source_type`، `source_id`، `shift_id`، `reversal_of` | `cash_shifts`، `fund_type` و `fund_id`: `cashboxes` یا `bank_accounts` |
| `checks` | چک‌های دریافتی (`in`) و پرداختی (`out`) | `direction`، `number`، `sayad_id`، `amount`، `due_date`، `status`، `bank_account_id`، `endorsed_to` | `bank_accounts`، `suppliers` |
| `check_events` | سابقه تغییر وضعیت چک | `check_id`، `event`، `from_status`، `to_status` | `checks` |
| `receipts` | دریافت‌ها؛ هر روش پرداخت یک ردیف | `number`، `party_type`، `party_id`، `amount`، `method`، `fund_type`، `fund_id`، `check_id`، `purpose`، `status`، `version` | `accounts`، `branches`، `checks`، `payment_methods` |
| `payments` | پرداخت‌ها، مثل دریافت‌ها | `number`، `party_type`، `party_id`، `amount`، `method`، `fund_type`، `fund_id`، `check_id`، `purpose`، `status`، `version` | `accounts`، `branches`، `checks`، `payment_methods` |
| `allocations` | کدام دریافت، پرداخت یا برگشت کدام فاکتور را تسویه کرده است | `doc_type`، `doc_id`، `by_type`، `by_id`، `amount` | `doc_type`: `sales` یا `purchases`؛ `by_type`: `receipts`، `payments`، `sales_returns` یا `purchase_returns` |
| `fund_transfers` | انتقال بین صندوق و بانک | `from_type`، `from_id`، `to_type`، `to_id`، `amount`، `fee`، `status` |  |
| `expense_categories` | دسته‌های هزینه و درآمد و حساب هر کدام | `name`، `kind`، `account_id`، `active` | `accounts` |
| `expenses` | هزینه‌ها | `number`، `doc_date`، `category_id`، `amount`، `fund_type`، `fund_id`، `status`، `version` | `branches`، `expense_categories` |
| `incomes` | درآمدهای دیگر | `number`، `doc_date`، `category_id`، `amount`، `fund_type`، `fund_id`، `status`، `version` | `branches`، `expense_categories` |

### فروش

| جدول | کار | ستون‌های مهم | وصل به |
|---|---|---|---|
| `sales` | فاکتورها و پیش‌فاکتورها؛ `customer_id` خالی یعنی مشتری متفرقه | `number`، `doc_date`، `customer_id`، `warehouse_id`، `total`، `cost`، `is_installment`، `status`، `version` | `branches`، `cash_shifts`، `customers`، `price_levels`، `users`، `warehouses` |
| `sale_items` | ردیف‌های فاکتور؛ `net` درآمد ردیف پیش از مالیات است و `discount_auto` یعنی تخفیف دستی نبوده است | `sale_id`، `product_id`، `unit_qty`، `qty`، `price`، `discount`، `discount_auto`، `discount_rule_id`، `net`، `tax`، `cost` | `discount_rules`، `products`، `sales`، `units` |
| `sales_returns` | مرجوعی فروش | `number`، `sale_id`، `total`، `cost`، `refund`، `status` | `sales` |
| `sales_return_items` | کالاهای برگشتی؛ `damaged` یعنی معیوب | `return_id`، `sale_item_id`، `qty`، `net`، `damaged` | `sale_items`، `sales_returns` |
| `installments` | برنامه اقساط | `sale_id`، `customer_id`، `seq`، `due_date`، `amount`، `paid`، `status` | `customers`، `sales` |
| `installment_payments` | هر دریافت چقدر از کدام قسط را پرداخته است | `installment_id`، `receipt_id`، `amount`، `late_fee` | `installments`، `receipts` |

### خرید

| جدول | کار | ستون‌های مهم | وصل به |
|---|---|---|---|
| `purchase_orders` | سفارش خرید | `number`، `supplier_id`، `status`، `total` | `suppliers` |
| `purchase_order_items` | کالاهای سفارش و تعداد رسیده | `order_id`، `product_id`، `qty`، `received_qty`، `price` | `products`، `purchase_orders` |
| `purchases` | فاکتورهای خرید | `number`، `supplier_invoice_no`، `supplier_id`، `warehouse_id`، `freight`، `other_cost`، `total`، `status`، `version` | `branches`، `purchase_orders`، `suppliers`، `warehouses` |
| `purchase_items` | ردیف‌های خرید؛ `value` همان است که وارد انبار می‌شود | `purchase_id`، `product_id`، `qty`، `price`، `net`، `extra_cost`، `value`، `lot_no`، `expiry_date` | `products`، `purchases`، `units` |
| `purchase_returns` | برگشت از خرید | `number`، `purchase_id`، `total`، `cost`، `refund`، `status` | `purchases` |
| `purchase_return_items` | کالاهای برگشت‌داده‌شده | `return_id`، `purchase_item_id`، `qty`، `net`، `cost` | `purchase_items`، `purchase_returns` |

### سیستم

| جدول | کار | ستون‌های مهم | وصل به |
|---|---|---|---|
| `system_logs` | پیام‌های فنی برنامه | `at`، `level`، `source`، `message` |  |
| `backup_log` | سابقه پشتیبان‌گیری | `at`، `kind`، `path`، `sha256`، `ok`، `message` |  |

### نماها (view)

| جدول | کار | ستون‌های مهم | وصل به |
|---|---|---|---|
| `v_sale_balance` | پرداخت‌شده و مانده هر فاکتور فروش؛ فاکتور باطل صفر است | `sale_id`، `total`، `paid`، `remaining` | `sales`، `allocations` |
| `v_purchase_balance` | پرداخت‌شده و مانده هر خرید | `purchase_id`، `total`، `paid`، `remaining` | `purchases`، `allocations` |

## قانون‌هایی که همیشه باید درست باشند

تابع `CheckBooks` در `internal/core/books.go` این‌ها را بررسی می‌کند. آزمون‌ها، دستور `--selftest` و برگه «سلامت اطلاعات» همین تابع را اجرا می‌کنند.

1. جمع بدهکار و بستانکار هر سند برابر است و هیچ سندی پیش‌نویس نمی‌ماند.
2. جمع ارزش `stock_balances` با مانده حساب موجودی کالا برابر است.
3. `stock_balances` با جمع `stock_movements` و با جمع `qty_left` در `stock_layers` برابر است.
4. مانده هر صندوق و بانک در `cashbox_transactions` با دفتر حسابداری برابر است.
5. هیچ فاکتوری بیشتر از مبلغ خود تسویه نمی‌شود.
6. جمع چک‌های باز دریافتی و پرداختی با حساب‌های اسناد دریافتنی و پرداختنی برابر است.
7. تعداد سریال‌های موجود با موجودی همان کالا برابر است.

سند مالی پاک نمی‌شود. ابطال و ویرایش از `core.ReverseDoc` می‌گذرد: حرکت انبار، پول و سند حسابداری با ردیف‌های معکوس برگشت می‌خورد، نسخه قبلی در `document_versions` می‌ماند و سند ویرایش‌شده دوباره با همان شناسه ثبت می‌شود.

## تریگرها

| تریگر | جدول | چه چیزی را نمی‌گذارد |
|---|---|---|
| `audit_no_update` | `audit_logs` | تغییر تاریخچه |
| `audit_no_delete` | `audit_logs` | حذف تاریخچه |
| `journal_no_direct_post` | `journal_entries` | ساخت سند با وضعیتی غیر از پیش‌نویس |
| `journal_post_balanced` | `journal_entries` | ثبت نهایی سند نامتوازن یا کمتر از دو ردیف |
| `journal_posted_locked` | `journal_entries` | تغییر سند ثبت‌شده |
| `journal_no_delete` | `journal_entries` | حذف سند ثبت‌شده |
| `journal_line_insert` | `journal_lines` | ردیف تازه در سند ثبت‌شده، یا روی حسابی که معین نیست |
| `journal_line_update` | `journal_lines` | تغییر ردیف |
| `journal_line_delete` | `journal_lines` | حذف ردیف سند ثبت‌شده |
| `stock_mov_no_update` | `stock_movements` | تغییر حرکت انبار |
| `stock_mov_no_delete` | `stock_movements` | حذف حرکت انبار |
| `cash_tx_no_update` | `cashbox_transactions` | تغییر گردش پول |
| `cash_tx_no_delete` | `cashbox_transactions` | حذف گردش پول |

ایندکس یکتای `one_open_shift` نمی‌گذارد یک صندوق دو شیفت باز داشته باشد و `stock_movements_reversal` نمی‌گذارد یک حرکت دو بار برگشت بخورد. موجودی منفی را شرط `CHECK(qty >= 0)` در `stock_balances` رد می‌کند.
