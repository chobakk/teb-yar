-- طب یار: schema version 1
-- Money: INTEGER rials. Quantity: INTEGER thousandths of the base unit (1 piece = 1000).
-- Rates: INTEGER basis points (10% = 1000). doc_date: 'YYYY-MM-DD' Gregorian. created_at: 'YYYY-MM-DD HH:MM:SS' local.

CREATE TABLE system_settings (key TEXT PRIMARY KEY, value TEXT NOT NULL);
CREATE TABLE sequences (name TEXT PRIMARY KEY, value INTEGER NOT NULL);

CREATE TABLE branches (
  id INTEGER PRIMARY KEY, name TEXT NOT NULL UNIQUE, phone TEXT NOT NULL DEFAULT '', address TEXT NOT NULL DEFAULT '',
  active INTEGER NOT NULL DEFAULT 1);

-- ---------- users ----------
CREATE TABLE roles (id INTEGER PRIMARY KEY, key TEXT UNIQUE, name TEXT NOT NULL UNIQUE, is_system INTEGER NOT NULL DEFAULT 0);
CREATE TABLE permissions (key TEXT PRIMARY KEY, title TEXT NOT NULL, section TEXT NOT NULL, sort INTEGER NOT NULL DEFAULT 0);
CREATE TABLE role_permissions (
  role_id INTEGER NOT NULL REFERENCES roles(id) ON DELETE CASCADE,
  permission TEXT NOT NULL REFERENCES permissions(key) ON DELETE CASCADE, PRIMARY KEY(role_id, permission));
CREATE TABLE users (
  id INTEGER PRIMARY KEY, username TEXT NOT NULL UNIQUE COLLATE NOCASE, full_name TEXT NOT NULL,
  password_hash TEXT NOT NULL, phone TEXT NOT NULL DEFAULT '',
  branch_id INTEGER REFERENCES branches(id),           -- NULL = all branches
  active INTEGER NOT NULL DEFAULT 1, must_change_password INTEGER NOT NULL DEFAULT 0,
  failed_logins INTEGER NOT NULL DEFAULT 0, locked_until TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL, last_login_at TEXT NOT NULL DEFAULT '');
CREATE TABLE user_roles (
  user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  role_id INTEGER NOT NULL REFERENCES roles(id), PRIMARY KEY(user_id, role_id));
CREATE TABLE sessions (
  token_hash TEXT PRIMARY KEY, user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  created_at TEXT NOT NULL, last_seen TEXT NOT NULL, ip TEXT NOT NULL DEFAULT '', device TEXT NOT NULL DEFAULT '');
CREATE TABLE audit_logs (
  id INTEGER PRIMARY KEY, at TEXT NOT NULL, user_id INTEGER, username TEXT NOT NULL DEFAULT '',
  action TEXT NOT NULL, entity TEXT NOT NULL DEFAULT '', entity_id INTEGER, summary TEXT NOT NULL DEFAULT '',
  before_json TEXT NOT NULL DEFAULT '', after_json TEXT NOT NULL DEFAULT '', ip TEXT NOT NULL DEFAULT '', device TEXT NOT NULL DEFAULT '');
CREATE INDEX audit_at ON audit_logs(at);
CREATE INDEX audit_entity ON audit_logs(entity, entity_id);
CREATE TRIGGER audit_no_update BEFORE UPDATE ON audit_logs BEGIN SELECT RAISE(ABORT, 'audit log is append-only'); END;
CREATE TRIGGER audit_no_delete BEFORE DELETE ON audit_logs BEGIN SELECT RAISE(ABORT, 'audit log is append-only'); END;
CREATE TABLE idempotency_keys (key TEXT PRIMARY KEY, response TEXT NOT NULL, created_at TEXT NOT NULL);
-- Snapshot of a document BEFORE each edit/void.
CREATE TABLE document_versions (
  id INTEGER PRIMARY KEY, doc_type TEXT NOT NULL, doc_id INTEGER NOT NULL, version INTEGER NOT NULL,
  snapshot TEXT NOT NULL, reason TEXT NOT NULL DEFAULT '', user_id INTEGER, created_at TEXT NOT NULL);
CREATE INDEX document_versions_doc ON document_versions(doc_type, doc_id);
CREATE TABLE attachments (
  id INTEGER PRIMARY KEY, owner_type TEXT NOT NULL, owner_id INTEGER NOT NULL, name TEXT NOT NULL, mime TEXT NOT NULL,
  size INTEGER NOT NULL, data BLOB NOT NULL, created_at TEXT NOT NULL, user_id INTEGER);
CREATE INDEX attachments_owner ON attachments(owner_type, owner_id);
CREATE TABLE notifications (
  id INTEGER PRIMARY KEY, kind TEXT NOT NULL, ref_key TEXT NOT NULL UNIQUE, title TEXT NOT NULL, body TEXT NOT NULL DEFAULT '',
  link TEXT NOT NULL DEFAULT '', created_at TEXT NOT NULL, dismissed_at TEXT NOT NULL DEFAULT '');

-- ---------- accounting ----------
CREATE TABLE fiscal_periods (
  id INTEGER PRIMARY KEY, name TEXT NOT NULL, start_date TEXT NOT NULL, end_date TEXT NOT NULL,
  status TEXT NOT NULL DEFAULT 'open' CHECK(status IN('open','closed')), closed_at TEXT NOT NULL DEFAULT '', closed_by INTEGER,
  CHECK(start_date <= end_date));
CREATE TABLE accounts (
  id INTEGER PRIMARY KEY, code TEXT NOT NULL UNIQUE, name TEXT NOT NULL,
  level INTEGER NOT NULL CHECK(level IN(1,2,3)),        -- 1 گروه، 2 کل، 3 معین (only level 3 is posted to)
  parent_id INTEGER REFERENCES accounts(id),
  type TEXT NOT NULL CHECK(type IN('asset','liability','equity','revenue','expense')),  -- expense includes COGS
  nature TEXT NOT NULL CHECK(nature IN('debit','credit')),
  sys_key TEXT UNIQUE, active INTEGER NOT NULL DEFAULT 1);
CREATE TABLE journal_entries (
  id INTEGER PRIMARY KEY, number INTEGER NOT NULL UNIQUE, entry_date TEXT NOT NULL, created_at TEXT NOT NULL,
  description TEXT NOT NULL, kind TEXT NOT NULL DEFAULT 'normal' CHECK(kind IN('normal','manual','adjust','reversal','opening','closing')),
  source_type TEXT NOT NULL DEFAULT '', source_id INTEGER, reversal_of INTEGER REFERENCES journal_entries(id),
  reversed_by INTEGER REFERENCES journal_entries(id), fiscal_period_id INTEGER NOT NULL REFERENCES fiscal_periods(id),
  branch_id INTEGER REFERENCES branches(id), user_id INTEGER,
  status TEXT NOT NULL DEFAULT 'draft' CHECK(status IN('draft','posted')));
CREATE INDEX journal_date ON journal_entries(entry_date);
CREATE INDEX journal_source ON journal_entries(source_type, source_id);
CREATE TABLE journal_lines (
  id INTEGER PRIMARY KEY, entry_id INTEGER NOT NULL REFERENCES journal_entries(id),
  account_id INTEGER NOT NULL REFERENCES accounts(id),
  party_type TEXT NOT NULL DEFAULT '', party_id INTEGER,  -- تفصیلی: customer, supplier, cashbox, bank, user, other
  debit INTEGER NOT NULL DEFAULT 0 CHECK(debit >= 0), credit INTEGER NOT NULL DEFAULT 0 CHECK(credit >= 0),
  description TEXT NOT NULL DEFAULT '', CHECK((debit = 0) <> (credit = 0)));
CREATE INDEX journal_lines_entry ON journal_lines(entry_id);
CREATE INDEX journal_lines_account ON journal_lines(account_id);
CREATE INDEX journal_lines_party ON journal_lines(party_type, party_id);
CREATE TRIGGER journal_post_balanced BEFORE UPDATE OF status ON journal_entries WHEN NEW.status = 'posted' AND OLD.status = 'draft'
  AND (SELECT COUNT(*) < 2 OR COALESCE(SUM(debit),0) <> COALESCE(SUM(credit),0) FROM journal_lines WHERE entry_id = NEW.id)
  BEGIN SELECT RAISE(ABORT, 'journal entry is not balanced'); END;
CREATE TRIGGER journal_no_direct_post BEFORE INSERT ON journal_entries WHEN NEW.status <> 'draft'
  BEGIN SELECT RAISE(ABORT, 'insert journal entries as draft'); END;
CREATE TRIGGER journal_posted_locked BEFORE UPDATE OF number, entry_date, created_at, description, kind, source_type, source_id, reversal_of, fiscal_period_id, status ON journal_entries
  WHEN OLD.status = 'posted' BEGIN SELECT RAISE(ABORT, 'posted journal entry is locked'); END;
CREATE TRIGGER journal_no_delete BEFORE DELETE ON journal_entries WHEN OLD.status = 'posted' BEGIN SELECT RAISE(ABORT, 'posted journal entry cannot be deleted'); END;
CREATE TRIGGER journal_line_insert BEFORE INSERT ON journal_lines
  WHEN (SELECT status FROM journal_entries WHERE id = NEW.entry_id) <> 'draft' OR (SELECT level FROM accounts WHERE id = NEW.account_id) <> 3
  BEGIN SELECT RAISE(ABORT, 'line needs a draft entry and a level-3 account'); END;
CREATE TRIGGER journal_line_update BEFORE UPDATE ON journal_lines BEGIN SELECT RAISE(ABORT, 'journal lines are append-only'); END;
CREATE TRIGGER journal_line_delete BEFORE DELETE ON journal_lines
  WHEN (SELECT status FROM journal_entries WHERE id = OLD.entry_id) = 'posted' BEGIN SELECT RAISE(ABORT, 'journal lines are append-only'); END;

-- ---------- products ----------
CREATE TABLE product_categories (id INTEGER PRIMARY KEY, name TEXT NOT NULL, parent_id INTEGER REFERENCES product_categories(id), UNIQUE(name, parent_id));
CREATE TABLE brands (id INTEGER PRIMARY KEY, name TEXT NOT NULL UNIQUE);
CREATE TABLE units (id INTEGER PRIMARY KEY, name TEXT NOT NULL UNIQUE);
CREATE TABLE price_levels (id INTEGER PRIMARY KEY, name TEXT NOT NULL UNIQUE, sort INTEGER NOT NULL DEFAULT 0); -- 1 خرده، 2 عمده، ...
CREATE TABLE products (
  id INTEGER PRIMARY KEY, code TEXT NOT NULL UNIQUE, name TEXT NOT NULL, description TEXT NOT NULL DEFAULT '',
  category_id INTEGER REFERENCES product_categories(id), brand_id INTEGER REFERENCES brands(id), model TEXT NOT NULL DEFAULT '',
  unit_id INTEGER NOT NULL REFERENCES units(id),
  purchase_price INTEGER NOT NULL DEFAULT 0, sale_price INTEGER NOT NULL DEFAULT 0,   -- per base unit; sale_price = retail (level 1)
  discount_rate INTEGER NOT NULL DEFAULT 0, tax_rate INTEGER,                          -- tax_rate NULL = default from settings
  min_stock INTEGER NOT NULL DEFAULT 0, is_service INTEGER NOT NULL DEFAULT 0,
  track_serial INTEGER NOT NULL DEFAULT 0, track_expiry INTEGER NOT NULL DEFAULT 0,
  attrs TEXT NOT NULL DEFAULT '[]',                                                   -- JSON [{name,value}]
  image_id INTEGER, active INTEGER NOT NULL DEFAULT 1, created_at TEXT NOT NULL, updated_at TEXT NOT NULL,
  search TEXT NOT NULL DEFAULT '');                                                   -- normalized name+code+brand+barcodes
CREATE TABLE product_barcodes (barcode TEXT PRIMARY KEY, product_id INTEGER NOT NULL REFERENCES products(id) ON DELETE CASCADE, unit_id INTEGER REFERENCES units(id));
CREATE INDEX product_barcodes_product ON product_barcodes(product_id);
CREATE TABLE product_units (   -- extra units: 1 unit = factor base-thousandths (carton of 12 = 12000)
  product_id INTEGER NOT NULL REFERENCES products(id) ON DELETE CASCADE, unit_id INTEGER NOT NULL REFERENCES units(id),
  factor INTEGER NOT NULL CHECK(factor > 0), PRIMARY KEY(product_id, unit_id));
CREATE TABLE product_prices (product_id INTEGER NOT NULL REFERENCES products(id) ON DELETE CASCADE, level_id INTEGER NOT NULL REFERENCES price_levels(id), price INTEGER NOT NULL, PRIMARY KEY(product_id, level_id));
CREATE TABLE price_history (
  id INTEGER PRIMARY KEY, product_id INTEGER NOT NULL REFERENCES products(id) ON DELETE CASCADE, field TEXT NOT NULL,  -- purchase_price, sale_price, level:<id>
  old_price INTEGER NOT NULL, new_price INTEGER NOT NULL, at TEXT NOT NULL, user_id INTEGER, reason TEXT NOT NULL DEFAULT '');
CREATE INDEX price_history_product ON price_history(product_id);

-- ---------- stock ----------
CREATE TABLE warehouses (id INTEGER PRIMARY KEY, name TEXT NOT NULL UNIQUE, branch_id INTEGER NOT NULL REFERENCES branches(id), address TEXT NOT NULL DEFAULT '', active INTEGER NOT NULL DEFAULT 1);
CREATE TABLE stock_movements (   -- append-only; the only source of stock truth
  id INTEGER PRIMARY KEY, doc_date TEXT NOT NULL, created_at TEXT NOT NULL, product_id INTEGER NOT NULL REFERENCES products(id),
  warehouse_id INTEGER NOT NULL REFERENCES warehouses(id),
  kind TEXT NOT NULL,            -- opening,purchase,purchase_return,sale,sale_return,transfer_in,transfer_out,receipt,issue,waste,count,adjust,reversal,revise,revalue
  qty INTEGER NOT NULL, value INTEGER NOT NULL,   -- signed
  source_type TEXT NOT NULL, source_id INTEGER NOT NULL, line_id INTEGER, lot_no TEXT NOT NULL DEFAULT '', mfg_date TEXT NOT NULL DEFAULT '', expiry_date TEXT NOT NULL DEFAULT '',
  reason TEXT NOT NULL DEFAULT '', reversal_of INTEGER REFERENCES stock_movements(id),
  base_id INTEGER REFERENCES stock_movements(id),   -- kind revise: the inbound movement whose quantity/cost was corrected
  user_id INTEGER);
CREATE INDEX stock_movements_product ON stock_movements(product_id, warehouse_id);
CREATE INDEX stock_movements_source ON stock_movements(source_type, source_id);
CREATE INDEX stock_movements_date ON stock_movements(doc_date);
CREATE UNIQUE INDEX stock_movements_reversal ON stock_movements(reversal_of) WHERE reversal_of IS NOT NULL;
CREATE TRIGGER stock_mov_no_update BEFORE UPDATE ON stock_movements BEGIN SELECT RAISE(ABORT, 'stock movements are append-only'); END;
CREATE TRIGGER stock_mov_no_delete BEFORE DELETE ON stock_movements BEGIN SELECT RAISE(ABORT, 'stock movements are append-only'); END;
CREATE TABLE stock_balances (   -- running totals kept by the stock engine
  product_id INTEGER NOT NULL REFERENCES products(id), warehouse_id INTEGER NOT NULL REFERENCES warehouses(id),
  qty INTEGER NOT NULL DEFAULT 0 CHECK(qty >= 0), value INTEGER NOT NULL DEFAULT 0, PRIMARY KEY(product_id, warehouse_id));
CREATE TABLE stock_layers (     -- one per inbound movement: FIFO cost and lot/expiry tracking
  id INTEGER PRIMARY KEY, movement_id INTEGER NOT NULL REFERENCES stock_movements(id), product_id INTEGER NOT NULL, warehouse_id INTEGER NOT NULL,
  doc_date TEXT NOT NULL, lot_no TEXT NOT NULL DEFAULT '', mfg_date TEXT NOT NULL DEFAULT '', expiry_date TEXT NOT NULL DEFAULT '',
  qty_in INTEGER NOT NULL, value_in INTEGER NOT NULL, qty_left INTEGER NOT NULL CHECK(qty_left >= 0), value_left INTEGER NOT NULL);
CREATE INDEX stock_layers_open ON stock_layers(product_id, warehouse_id, qty_left);
CREATE INDEX stock_layers_movement ON stock_layers(movement_id);
CREATE TABLE stock_consumptions (movement_id INTEGER NOT NULL REFERENCES stock_movements(id), layer_id INTEGER NOT NULL REFERENCES stock_layers(id), qty INTEGER NOT NULL, value INTEGER NOT NULL);
CREATE INDEX stock_consumptions_movement ON stock_consumptions(movement_id);
CREATE TABLE product_serials (
  id INTEGER PRIMARY KEY, product_id INTEGER NOT NULL REFERENCES products(id), serial TEXT NOT NULL, warehouse_id INTEGER REFERENCES warehouses(id),
  status TEXT NOT NULL DEFAULT 'in_stock' CHECK(status IN('in_stock','out')), in_source TEXT NOT NULL DEFAULT '', out_source TEXT NOT NULL DEFAULT '', UNIQUE(product_id, serial));
CREATE TABLE serial_moves (movement_id INTEGER NOT NULL REFERENCES stock_movements(id), serial_id INTEGER NOT NULL REFERENCES product_serials(id), PRIMARY KEY(movement_id, serial_id));
CREATE TABLE stock_documents (  -- رسید، حواله، اصلاح، ضایعات، موجودی اولیه
  id INTEGER PRIMARY KEY, number INTEGER NOT NULL, kind TEXT NOT NULL CHECK(kind IN('opening','receipt','issue','adjust','waste')), doc_date TEXT NOT NULL,
  warehouse_id INTEGER NOT NULL REFERENCES warehouses(id), reason TEXT NOT NULL DEFAULT '', note TEXT NOT NULL DEFAULT '', status TEXT NOT NULL DEFAULT 'posted',
  version INTEGER NOT NULL DEFAULT 1, user_id INTEGER, created_at TEXT NOT NULL, UNIQUE(kind, number));
CREATE TABLE stock_document_items (id INTEGER PRIMARY KEY, document_id INTEGER NOT NULL REFERENCES stock_documents(id), product_id INTEGER NOT NULL REFERENCES products(id),
  qty INTEGER NOT NULL, unit_cost INTEGER NOT NULL DEFAULT 0, value INTEGER NOT NULL DEFAULT 0, lot_no TEXT NOT NULL DEFAULT '', mfg_date TEXT NOT NULL DEFAULT '', expiry_date TEXT NOT NULL DEFAULT '', serials TEXT NOT NULL DEFAULT '[]', note TEXT NOT NULL DEFAULT '');
CREATE TABLE stock_counts (id INTEGER PRIMARY KEY, number INTEGER NOT NULL UNIQUE, doc_date TEXT NOT NULL, warehouse_id INTEGER NOT NULL REFERENCES warehouses(id), status TEXT NOT NULL DEFAULT 'open' CHECK(status IN('open','posted','void')), note TEXT NOT NULL DEFAULT '', user_id INTEGER, created_at TEXT NOT NULL, posted_at TEXT NOT NULL DEFAULT '');
CREATE TABLE stock_count_items (id INTEGER PRIMARY KEY, count_id INTEGER NOT NULL REFERENCES stock_counts(id) ON DELETE CASCADE, product_id INTEGER NOT NULL REFERENCES products(id), system_qty INTEGER NOT NULL, counted_qty INTEGER, diff_value INTEGER NOT NULL DEFAULT 0, UNIQUE(count_id, product_id));
CREATE TABLE transfers (id INTEGER PRIMARY KEY, number INTEGER NOT NULL UNIQUE, doc_date TEXT NOT NULL, from_warehouse_id INTEGER NOT NULL REFERENCES warehouses(id), to_warehouse_id INTEGER NOT NULL REFERENCES warehouses(id), note TEXT NOT NULL DEFAULT '', status TEXT NOT NULL DEFAULT 'posted', user_id INTEGER, created_at TEXT NOT NULL, CHECK(from_warehouse_id <> to_warehouse_id));
CREATE TABLE transfer_items (id INTEGER PRIMARY KEY, transfer_id INTEGER NOT NULL REFERENCES transfers(id), product_id INTEGER NOT NULL REFERENCES products(id), qty INTEGER NOT NULL CHECK(qty > 0), value INTEGER NOT NULL DEFAULT 0, lot_no TEXT NOT NULL DEFAULT '', serials TEXT NOT NULL DEFAULT '[]');
CREATE TABLE consignments (  -- کالای امانی: outside owned stock and the ledger
  id INTEGER PRIMARY KEY, number INTEGER NOT NULL UNIQUE, direction TEXT NOT NULL CHECK(direction IN('in','out')), doc_date TEXT NOT NULL, due_date TEXT NOT NULL DEFAULT '',
  party_type TEXT NOT NULL, party_id INTEGER NOT NULL, product_id INTEGER NOT NULL REFERENCES products(id), warehouse_id INTEGER NOT NULL REFERENCES warehouses(id),
  qty INTEGER NOT NULL CHECK(qty > 0), returned_qty INTEGER NOT NULL DEFAULT 0, status TEXT NOT NULL DEFAULT 'open', note TEXT NOT NULL DEFAULT '', user_id INTEGER, created_at TEXT NOT NULL);

-- ---------- parties ----------
CREATE TABLE customer_groups (id INTEGER PRIMARY KEY, name TEXT NOT NULL UNIQUE, discount_rate INTEGER NOT NULL DEFAULT 0, price_level_id INTEGER REFERENCES price_levels(id));
CREATE TABLE customers (
  id INTEGER PRIMARY KEY, code TEXT NOT NULL UNIQUE, name TEXT NOT NULL, phone TEXT NOT NULL DEFAULT '', phone2 TEXT NOT NULL DEFAULT '', address TEXT NOT NULL DEFAULT '',
  national_id TEXT NOT NULL DEFAULT '', economic_code TEXT NOT NULL DEFAULT '', birth_date TEXT NOT NULL DEFAULT '', info TEXT NOT NULL DEFAULT '',
  group_id INTEGER REFERENCES customer_groups(id), credit_limit INTEGER NOT NULL DEFAULT 0,  -- 0 = no limit
  discount_rate INTEGER NOT NULL DEFAULT 0, price_level_id INTEGER REFERENCES price_levels(id), is_vip INTEGER NOT NULL DEFAULT 0, points INTEGER NOT NULL DEFAULT 0,
  active INTEGER NOT NULL DEFAULT 1, created_at TEXT NOT NULL, updated_at TEXT NOT NULL, search TEXT NOT NULL DEFAULT '');
CREATE TABLE suppliers (
  id INTEGER PRIMARY KEY, code TEXT NOT NULL UNIQUE, name TEXT NOT NULL, contact_name TEXT NOT NULL DEFAULT '', phone TEXT NOT NULL DEFAULT '', phone2 TEXT NOT NULL DEFAULT '', address TEXT NOT NULL DEFAULT '',
  national_id TEXT NOT NULL DEFAULT '', economic_code TEXT NOT NULL DEFAULT '', bank_info TEXT NOT NULL DEFAULT '', info TEXT NOT NULL DEFAULT '', payment_days INTEGER NOT NULL DEFAULT 0,
  active INTEGER NOT NULL DEFAULT 1, created_at TEXT NOT NULL, updated_at TEXT NOT NULL, search TEXT NOT NULL DEFAULT '');
CREATE TABLE party_notes (id INTEGER PRIMARY KEY, party_type TEXT NOT NULL, party_id INTEGER NOT NULL, note TEXT NOT NULL, created_at TEXT NOT NULL, user_id INTEGER);
CREATE TABLE party_adjustments (id INTEGER PRIMARY KEY, number INTEGER NOT NULL UNIQUE, party_type TEXT NOT NULL, party_id INTEGER NOT NULL, doc_date TEXT NOT NULL, kind TEXT NOT NULL CHECK(kind IN('opening','debit','credit')), amount INTEGER NOT NULL, note TEXT NOT NULL DEFAULT '', status TEXT NOT NULL DEFAULT 'posted', user_id INTEGER, created_at TEXT NOT NULL); -- amount signed for opening (+ = party owes us)
CREATE TABLE loyalty_points (id INTEGER PRIMARY KEY, customer_id INTEGER NOT NULL REFERENCES customers(id), points INTEGER NOT NULL, reason TEXT NOT NULL, source_type TEXT NOT NULL DEFAULT '', source_id INTEGER, at TEXT NOT NULL);

-- ---------- money ----------
CREATE TABLE cashboxes (id INTEGER PRIMARY KEY, name TEXT NOT NULL UNIQUE, branch_id INTEGER NOT NULL REFERENCES branches(id), active INTEGER NOT NULL DEFAULT 1);
CREATE TABLE bank_accounts (id INTEGER PRIMARY KEY, name TEXT NOT NULL UNIQUE, bank_name TEXT NOT NULL DEFAULT '', branch_name TEXT NOT NULL DEFAULT '', account_no TEXT NOT NULL DEFAULT '', card_no TEXT NOT NULL DEFAULT '', sheba TEXT NOT NULL DEFAULT '', has_pos INTEGER NOT NULL DEFAULT 0, active INTEGER NOT NULL DEFAULT 1);
CREATE TABLE payment_methods (key TEXT PRIMARY KEY, name TEXT NOT NULL, fund_type TEXT NOT NULL, active INTEGER NOT NULL DEFAULT 1, sort INTEGER NOT NULL DEFAULT 0); -- cash,card,transfer,check
CREATE TABLE cash_shifts (id INTEGER PRIMARY KEY, cashbox_id INTEGER NOT NULL REFERENCES cashboxes(id), user_id INTEGER NOT NULL, opened_at TEXT NOT NULL, opening_amount INTEGER NOT NULL, closed_at TEXT NOT NULL DEFAULT '', closed_by INTEGER, expected_amount INTEGER, counted_amount INTEGER, difference INTEGER, note TEXT NOT NULL DEFAULT '');
CREATE UNIQUE INDEX one_open_shift ON cash_shifts(cashbox_id) WHERE closed_at = '';
CREATE TABLE cashbox_transactions (  -- every movement of a cashbox or bank account; append-only
  id INTEGER PRIMARY KEY, fund_type TEXT NOT NULL CHECK(fund_type IN('cashbox','bank')), fund_id INTEGER NOT NULL, amount INTEGER NOT NULL, -- signed
  doc_date TEXT NOT NULL, created_at TEXT NOT NULL, method TEXT NOT NULL DEFAULT 'cash', tracking_no TEXT NOT NULL DEFAULT '', description TEXT NOT NULL DEFAULT '',
  source_type TEXT NOT NULL, source_id INTEGER NOT NULL, shift_id INTEGER REFERENCES cash_shifts(id), reversal_of INTEGER, user_id INTEGER);
CREATE INDEX cashbox_tx_fund ON cashbox_transactions(fund_type, fund_id, doc_date);
CREATE INDEX cashbox_tx_source ON cashbox_transactions(source_type, source_id);
CREATE TRIGGER cash_tx_no_update BEFORE UPDATE ON cashbox_transactions BEGIN SELECT RAISE(ABORT, 'cash transactions are append-only'); END;
CREATE TRIGGER cash_tx_no_delete BEFORE DELETE ON cashbox_transactions BEGIN SELECT RAISE(ABORT, 'cash transactions are append-only'); END;
CREATE TABLE checks (
  id INTEGER PRIMARY KEY, direction TEXT NOT NULL CHECK(direction IN('in','out')), number TEXT NOT NULL, sayad_id TEXT NOT NULL DEFAULT '', amount INTEGER NOT NULL CHECK(amount > 0),
  issue_date TEXT NOT NULL DEFAULT '', due_date TEXT NOT NULL, bank_name TEXT NOT NULL DEFAULT '', bank_branch TEXT NOT NULL DEFAULT '', owner_name TEXT NOT NULL DEFAULT '',
  party_type TEXT NOT NULL DEFAULT '', party_id INTEGER, bank_account_id INTEGER REFERENCES bank_accounts(id),   -- out: drawn on; in: deposited to
  status TEXT NOT NULL DEFAULT 'open' CHECK(status IN('open','deposited','endorsed','cleared','bounced','void')), endorsed_to INTEGER REFERENCES suppliers(id),
  note TEXT NOT NULL DEFAULT '', created_at TEXT NOT NULL, user_id INTEGER);
CREATE INDEX checks_due ON checks(status, due_date);
CREATE TABLE check_events (id INTEGER PRIMARY KEY, check_id INTEGER NOT NULL REFERENCES checks(id), event TEXT NOT NULL, doc_date TEXT NOT NULL, from_status TEXT NOT NULL, to_status TEXT NOT NULL, note TEXT NOT NULL DEFAULT '', user_id INTEGER, created_at TEXT NOT NULL);
CREATE TABLE receipts (   -- دریافت؛ one row per payment method
  id INTEGER PRIMARY KEY, number INTEGER NOT NULL UNIQUE, doc_date TEXT NOT NULL, party_type TEXT NOT NULL DEFAULT '', party_id INTEGER, amount INTEGER NOT NULL CHECK(amount > 0),
  method TEXT NOT NULL REFERENCES payment_methods(key), fund_type TEXT NOT NULL DEFAULT '', fund_id INTEGER, check_id INTEGER REFERENCES checks(id),
  purpose TEXT NOT NULL DEFAULT 'party' CHECK(purpose IN('party','deposit','other')), account_id INTEGER REFERENCES accounts(id), -- counter account when purpose = other
  tracking_no TEXT NOT NULL DEFAULT '', description TEXT NOT NULL DEFAULT '', source_type TEXT NOT NULL DEFAULT '', source_id INTEGER, branch_id INTEGER REFERENCES branches(id),
  status TEXT NOT NULL DEFAULT 'posted' CHECK(status IN('posted','void')), version INTEGER NOT NULL DEFAULT 1, user_id INTEGER, created_at TEXT NOT NULL);
CREATE INDEX receipts_party ON receipts(party_type, party_id);
CREATE INDEX receipts_source ON receipts(source_type, source_id);
CREATE TABLE payments (   -- پرداخت؛ same shape as receipts
  id INTEGER PRIMARY KEY, number INTEGER NOT NULL UNIQUE, doc_date TEXT NOT NULL, party_type TEXT NOT NULL DEFAULT '', party_id INTEGER, amount INTEGER NOT NULL CHECK(amount > 0),
  method TEXT NOT NULL REFERENCES payment_methods(key), fund_type TEXT NOT NULL DEFAULT '', fund_id INTEGER, check_id INTEGER REFERENCES checks(id),
  purpose TEXT NOT NULL DEFAULT 'party' CHECK(purpose IN('party','deposit','other')), account_id INTEGER REFERENCES accounts(id),
  tracking_no TEXT NOT NULL DEFAULT '', description TEXT NOT NULL DEFAULT '', source_type TEXT NOT NULL DEFAULT '', source_id INTEGER, branch_id INTEGER REFERENCES branches(id),
  status TEXT NOT NULL DEFAULT 'posted' CHECK(status IN('posted','void')), version INTEGER NOT NULL DEFAULT 1, user_id INTEGER, created_at TEXT NOT NULL);
CREATE INDEX payments_party ON payments(party_type, party_id);
CREATE INDEX payments_source ON payments(source_type, source_id);
CREATE TABLE allocations (  -- which receipt/payment/return settles which invoice
  id INTEGER PRIMARY KEY, doc_type TEXT NOT NULL CHECK(doc_type IN('sale','purchase')), doc_id INTEGER NOT NULL,
  by_type TEXT NOT NULL CHECK(by_type IN('receipt','payment','sale_return','purchase_return')), by_id INTEGER NOT NULL, amount INTEGER NOT NULL CHECK(amount > 0));
CREATE INDEX allocations_doc ON allocations(doc_type, doc_id);
CREATE INDEX allocations_by ON allocations(by_type, by_id);
CREATE TABLE fund_transfers (id INTEGER PRIMARY KEY, number INTEGER NOT NULL UNIQUE, doc_date TEXT NOT NULL, from_type TEXT NOT NULL, from_id INTEGER NOT NULL, to_type TEXT NOT NULL, to_id INTEGER NOT NULL, amount INTEGER NOT NULL CHECK(amount > 0), fee INTEGER NOT NULL DEFAULT 0, tracking_no TEXT NOT NULL DEFAULT '', note TEXT NOT NULL DEFAULT '', status TEXT NOT NULL DEFAULT 'posted', user_id INTEGER, created_at TEXT NOT NULL);
CREATE TABLE expense_categories (id INTEGER PRIMARY KEY, name TEXT NOT NULL, kind TEXT NOT NULL CHECK(kind IN('expense','income')), account_id INTEGER NOT NULL REFERENCES accounts(id), active INTEGER NOT NULL DEFAULT 1, UNIQUE(kind, name));
CREATE TABLE expenses (id INTEGER PRIMARY KEY, number INTEGER NOT NULL UNIQUE, doc_date TEXT NOT NULL, category_id INTEGER NOT NULL REFERENCES expense_categories(id), amount INTEGER NOT NULL CHECK(amount > 0), fund_type TEXT NOT NULL, fund_id INTEGER NOT NULL, tracking_no TEXT NOT NULL DEFAULT '', description TEXT NOT NULL DEFAULT '', branch_id INTEGER REFERENCES branches(id), status TEXT NOT NULL DEFAULT 'posted', version INTEGER NOT NULL DEFAULT 1, user_id INTEGER, created_at TEXT NOT NULL);
CREATE TABLE incomes (id INTEGER PRIMARY KEY, number INTEGER NOT NULL UNIQUE, doc_date TEXT NOT NULL, category_id INTEGER NOT NULL REFERENCES expense_categories(id), amount INTEGER NOT NULL CHECK(amount > 0), fund_type TEXT NOT NULL, fund_id INTEGER NOT NULL, tracking_no TEXT NOT NULL DEFAULT '', description TEXT NOT NULL DEFAULT '', branch_id INTEGER REFERENCES branches(id), status TEXT NOT NULL DEFAULT 'posted', version INTEGER NOT NULL DEFAULT 1, user_id INTEGER, created_at TEXT NOT NULL);

-- ---------- sales ----------
CREATE TABLE sales (
  id INTEGER PRIMARY KEY, number TEXT NOT NULL UNIQUE, doc_date TEXT NOT NULL, doc_time TEXT NOT NULL DEFAULT '', customer_id INTEGER REFERENCES customers(id), -- NULL = مشتری متفرقه
  branch_id INTEGER NOT NULL REFERENCES branches(id), warehouse_id INTEGER NOT NULL REFERENCES warehouses(id), shift_id INTEGER REFERENCES cash_shifts(id), seller_id INTEGER REFERENCES users(id),
  price_level_id INTEGER REFERENCES price_levels(id),
  gross INTEGER NOT NULL, item_discount INTEGER NOT NULL DEFAULT 0, invoice_discount INTEGER NOT NULL DEFAULT 0, tax INTEGER NOT NULL DEFAULT 0, extra INTEGER NOT NULL DEFAULT 0, -- extra: carriage etc. charged to customer
  total INTEGER NOT NULL, cost INTEGER NOT NULL DEFAULT 0,     -- total = gross - item_discount - invoice_discount + tax + extra + installment_fee
  is_installment INTEGER NOT NULL DEFAULT 0, installment_fee INTEGER NOT NULL DEFAULT 0, due_date TEXT NOT NULL DEFAULT '',
  status TEXT NOT NULL DEFAULT 'posted' CHECK(status IN('draft','posted','void')), void_reason TEXT NOT NULL DEFAULT '', note TEXT NOT NULL DEFAULT '',
  version INTEGER NOT NULL DEFAULT 1, user_id INTEGER, created_at TEXT NOT NULL, updated_at TEXT NOT NULL);
CREATE INDEX sales_date ON sales(doc_date);
CREATE INDEX sales_customer ON sales(customer_id);
CREATE TABLE sale_items (
  id INTEGER PRIMARY KEY, sale_id INTEGER NOT NULL REFERENCES sales(id), line_no INTEGER NOT NULL, product_id INTEGER NOT NULL REFERENCES products(id),
  unit_id INTEGER NOT NULL REFERENCES units(id), unit_factor INTEGER NOT NULL DEFAULT 1000, unit_qty INTEGER NOT NULL, qty INTEGER NOT NULL CHECK(qty > 0), -- qty in base thousandths; unit_qty in unit thousandths
  price INTEGER NOT NULL, gross INTEGER NOT NULL, discount INTEGER NOT NULL DEFAULT 0, invoice_discount INTEGER NOT NULL DEFAULT 0, tax_rate INTEGER NOT NULL DEFAULT 0, tax INTEGER NOT NULL DEFAULT 0,
  net INTEGER NOT NULL,           -- gross - discount - invoice_discount (before tax) = revenue of the line
  cost INTEGER NOT NULL DEFAULT 0, lot_no TEXT NOT NULL DEFAULT '', serials TEXT NOT NULL DEFAULT '[]', note TEXT NOT NULL DEFAULT '');
CREATE INDEX sale_items_sale ON sale_items(sale_id);
CREATE INDEX sale_items_product ON sale_items(product_id);
CREATE TABLE sales_returns (id INTEGER PRIMARY KEY, number INTEGER NOT NULL UNIQUE, sale_id INTEGER NOT NULL REFERENCES sales(id), doc_date TEXT NOT NULL, customer_id INTEGER, branch_id INTEGER, warehouse_id INTEGER NOT NULL, net INTEGER NOT NULL, tax INTEGER NOT NULL DEFAULT 0, total INTEGER NOT NULL, cost INTEGER NOT NULL DEFAULT 0, refund INTEGER NOT NULL DEFAULT 0, reason TEXT NOT NULL DEFAULT '', status TEXT NOT NULL DEFAULT 'posted', user_id INTEGER, created_at TEXT NOT NULL);
CREATE TABLE sales_return_items (id INTEGER PRIMARY KEY, return_id INTEGER NOT NULL REFERENCES sales_returns(id), sale_item_id INTEGER NOT NULL REFERENCES sale_items(id), product_id INTEGER NOT NULL, qty INTEGER NOT NULL CHECK(qty > 0), net INTEGER NOT NULL, tax INTEGER NOT NULL DEFAULT 0, cost INTEGER NOT NULL DEFAULT 0, damaged INTEGER NOT NULL DEFAULT 0, serials TEXT NOT NULL DEFAULT '[]');
CREATE TABLE installments (
  id INTEGER PRIMARY KEY, sale_id INTEGER NOT NULL REFERENCES sales(id), customer_id INTEGER NOT NULL REFERENCES customers(id), seq INTEGER NOT NULL, due_date TEXT NOT NULL,
  amount INTEGER NOT NULL CHECK(amount > 0), paid INTEGER NOT NULL DEFAULT 0, late_fee INTEGER NOT NULL DEFAULT 0, late_fee_paid INTEGER NOT NULL DEFAULT 0, status TEXT NOT NULL DEFAULT 'open' CHECK(status IN('open','paid','void')), UNIQUE(sale_id, seq));
CREATE TABLE installment_payments (id INTEGER PRIMARY KEY, installment_id INTEGER NOT NULL REFERENCES installments(id), receipt_id INTEGER NOT NULL REFERENCES receipts(id), amount INTEGER NOT NULL, late_fee INTEGER NOT NULL DEFAULT 0);

-- ---------- purchases ----------
CREATE TABLE purchase_orders (id INTEGER PRIMARY KEY, number INTEGER NOT NULL UNIQUE, supplier_id INTEGER NOT NULL REFERENCES suppliers(id), doc_date TEXT NOT NULL, expected_date TEXT NOT NULL DEFAULT '', status TEXT NOT NULL DEFAULT 'open' CHECK(status IN('open','partial','received','cancelled')), note TEXT NOT NULL DEFAULT '', total INTEGER NOT NULL DEFAULT 0, user_id INTEGER, created_at TEXT NOT NULL);
CREATE TABLE purchase_order_items (id INTEGER PRIMARY KEY, order_id INTEGER NOT NULL REFERENCES purchase_orders(id), product_id INTEGER NOT NULL REFERENCES products(id), qty INTEGER NOT NULL, received_qty INTEGER NOT NULL DEFAULT 0, price INTEGER NOT NULL DEFAULT 0);
CREATE TABLE purchases (
  id INTEGER PRIMARY KEY, number TEXT NOT NULL UNIQUE, supplier_invoice_no TEXT NOT NULL DEFAULT '', doc_date TEXT NOT NULL, supplier_id INTEGER NOT NULL REFERENCES suppliers(id), order_id INTEGER REFERENCES purchase_orders(id),
  branch_id INTEGER NOT NULL REFERENCES branches(id), warehouse_id INTEGER NOT NULL REFERENCES warehouses(id),
  gross INTEGER NOT NULL, item_discount INTEGER NOT NULL DEFAULT 0, invoice_discount INTEGER NOT NULL DEFAULT 0, tax INTEGER NOT NULL DEFAULT 0, freight INTEGER NOT NULL DEFAULT 0, other_cost INTEGER NOT NULL DEFAULT 0, -- both capitalised into stock cost
  total INTEGER NOT NULL, due_date TEXT NOT NULL DEFAULT '', status TEXT NOT NULL DEFAULT 'posted' CHECK(status IN('draft','posted','void')), void_reason TEXT NOT NULL DEFAULT '', note TEXT NOT NULL DEFAULT '',
  version INTEGER NOT NULL DEFAULT 1, user_id INTEGER, created_at TEXT NOT NULL, updated_at TEXT NOT NULL);
CREATE INDEX purchases_date ON purchases(doc_date);
CREATE INDEX purchases_supplier ON purchases(supplier_id);
CREATE TABLE purchase_items (
  id INTEGER PRIMARY KEY, purchase_id INTEGER NOT NULL REFERENCES purchases(id), line_no INTEGER NOT NULL, product_id INTEGER NOT NULL REFERENCES products(id), unit_id INTEGER NOT NULL REFERENCES units(id),
  unit_factor INTEGER NOT NULL DEFAULT 1000, unit_qty INTEGER NOT NULL, qty INTEGER NOT NULL CHECK(qty > 0), price INTEGER NOT NULL, gross INTEGER NOT NULL, discount INTEGER NOT NULL DEFAULT 0, invoice_discount INTEGER NOT NULL DEFAULT 0,
  tax_rate INTEGER NOT NULL DEFAULT 0, tax INTEGER NOT NULL DEFAULT 0, net INTEGER NOT NULL, extra_cost INTEGER NOT NULL DEFAULT 0, -- share of freight + other_cost
  value INTEGER NOT NULL,          -- net + extra_cost = what enters stock
  lot_no TEXT NOT NULL DEFAULT '', mfg_date TEXT NOT NULL DEFAULT '', expiry_date TEXT NOT NULL DEFAULT '', serials TEXT NOT NULL DEFAULT '[]');
CREATE INDEX purchase_items_purchase ON purchase_items(purchase_id);
CREATE INDEX purchase_items_product ON purchase_items(product_id);
CREATE TABLE purchase_returns (id INTEGER PRIMARY KEY, number INTEGER NOT NULL UNIQUE, purchase_id INTEGER NOT NULL REFERENCES purchases(id), doc_date TEXT NOT NULL, supplier_id INTEGER NOT NULL, branch_id INTEGER, warehouse_id INTEGER NOT NULL, net INTEGER NOT NULL, tax INTEGER NOT NULL DEFAULT 0, total INTEGER NOT NULL, cost INTEGER NOT NULL DEFAULT 0, refund INTEGER NOT NULL DEFAULT 0, reason TEXT NOT NULL DEFAULT '', status TEXT NOT NULL DEFAULT 'posted', user_id INTEGER, created_at TEXT NOT NULL);
CREATE TABLE purchase_return_items (id INTEGER PRIMARY KEY, return_id INTEGER NOT NULL REFERENCES purchase_returns(id), purchase_item_id INTEGER NOT NULL REFERENCES purchase_items(id), product_id INTEGER NOT NULL, qty INTEGER NOT NULL CHECK(qty > 0), net INTEGER NOT NULL, tax INTEGER NOT NULL DEFAULT 0, cost INTEGER NOT NULL DEFAULT 0, serials TEXT NOT NULL DEFAULT '[]');

-- ---------- system ----------
CREATE TABLE system_logs (id INTEGER PRIMARY KEY, at TEXT NOT NULL, level TEXT NOT NULL, source TEXT NOT NULL, message TEXT NOT NULL);
CREATE TABLE backup_log (id INTEGER PRIMARY KEY, at TEXT NOT NULL, kind TEXT NOT NULL, path TEXT NOT NULL, size INTEGER NOT NULL DEFAULT 0, sha256 TEXT NOT NULL DEFAULT '', ok INTEGER NOT NULL, message TEXT NOT NULL DEFAULT '');

-- Remaining balance per invoice (void documents count as zero).
CREATE VIEW v_sale_balance AS SELECT s.id AS sale_id, s.total, COALESCE((SELECT SUM(amount) FROM allocations a WHERE a.doc_type='sale' AND a.doc_id=s.id),0) AS paid,
  CASE WHEN s.status='posted' THEN s.total - COALESCE((SELECT SUM(amount) FROM allocations a WHERE a.doc_type='sale' AND a.doc_id=s.id),0) ELSE 0 END AS remaining FROM sales s;
CREATE VIEW v_purchase_balance AS SELECT p.id AS purchase_id, p.total, COALESCE((SELECT SUM(amount) FROM allocations a WHERE a.doc_type='purchase' AND a.doc_id=p.id),0) AS paid,
  CASE WHEN p.status='posted' THEN p.total - COALESCE((SELECT SUM(amount) FROM allocations a WHERE a.doc_type='purchase' AND a.doc_id=p.id),0) ELSE 0 END AS remaining FROM purchases p;
