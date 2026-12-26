package treasury

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"tebyar/internal/core"
	"tebyar/internal/core/coretest"
)

const today = "2026-12-26"

type M = core.M

type env struct {
	t         *testing.T
	a         *core.App
	api       *coretest.Client
	cust, sup int64
	bank      int64
}

func setup(t *testing.T) *env {
	t.Helper()
	e := &env{t: t, a: coretest.New(t)}
	Register(e.a)
	coretest.Must(t, e.a, func(c *core.Ctx) (err error) {
		if e.cust, err = c.AddParty("customer", "درمانگاه مهر"); err != nil {
			return err
		}
		if e.sup, err = c.AddParty("supplier", "پخش سلامت"); err != nil {
			return err
		}
		e.bank, err = c.Tx.Insert("bank_accounts", M{"name": "ملت"})
		return err
	})
	e.api = coretest.Login(t, e.a, "admin", "secret1")
	return e
}

func (e *env) books() {
	e.t.Helper()
	coretest.Must(e.t, e.a, func(c *core.Ctx) error { return c.CheckBooks() })
}

func (e *env) num(q string, args ...any) (n int64) {
	e.t.Helper()
	coretest.Must(e.t, e.a, func(c *core.Ctx) (err error) { n, err = c.Tx.Int(q, args...); return err })
	return n
}

func (e *env) want(what string, got, want int64) {
	e.t.Helper()
	if got != want {
		e.t.Errorf("%s = %d, want %d", what, got, want)
	}
}

func (e *env) balance(typ string, id int64) (n int64) {
	coretest.Must(e.t, e.a, func(c *core.Ctx) (err error) { n, err = c.PartyBalance(core.Party{Type: typ, ID: id}); return err })
	return n
}

func (e *env) account(key string) (n int64) {
	coretest.Must(e.t, e.a, func(c *core.Ctx) (err error) { n, err = c.AccountBalance(key, ""); return err })
	return n
}

func (e *env) post(path string, body any, status int) M {
	e.t.Helper()
	out := M{}
	e.api.Do("POST", path, body, status, &out)
	return out
}

func (e *env) get(path string) M {
	e.t.Helper()
	out := M{}
	e.api.Do("GET", path, nil, 200, &out)
	return out
}

// sale stores an unpaid invoice, optionally split into installments with the given due dates.
func (e *env) sale(number string, total int64, dues ...string) (id int64) {
	e.t.Helper()
	coretest.Must(e.t, e.a, func(c *core.Ctx) (err error) {
		id, err = c.Tx.Insert("sales", M{"number": number, "doc_date": "2026-10-01", "customer_id": e.cust, "branch_id": 1, "warehouse_id": 1, "gross": total, "total": total, "is_installment": len(dues) > 0, "created_at": c.Stamp(), "updated_at": c.Stamp()})
		if err != nil {
			return err
		}
		for i, d := range dues {
			if _, err := c.Tx.Insert("installments", M{"sale_id": id, "customer_id": e.cust, "seq": i + 1, "due_date": d, "amount": total / int64(len(dues))}); err != nil {
				return err
			}
		}
		_, err = c.Post(core.Entry{Date: "2026-10-01", Desc: "فروش", SourceType: "sale", SourceID: id, Lines: []core.Line{core.Dr("ar", total, core.Party{Type: "customer", ID: e.cust}), core.Cr("sales", total)}})
		return err
	})
	return id
}

func (e *env) purchase(total int64) (id int64) {
	e.t.Helper()
	coretest.Must(e.t, e.a, func(c *core.Ctx) (err error) {
		id, err = c.Tx.Insert("purchases", M{"number": "P1", "doc_date": "2026-10-01", "supplier_id": e.sup, "branch_id": 1, "warehouse_id": 1, "gross": total, "total": total, "created_at": c.Stamp(), "updated_at": c.Stamp()})
		if err != nil {
			return err
		}
		_, err = c.Post(core.Entry{Date: "2026-10-01", Desc: "خرید", SourceType: "purchase", SourceID: id, Lines: []core.Line{core.Dr("exp_misc", total), core.Cr("ap", total, core.Party{Type: "supplier", ID: e.sup})}})
		return err
	})
	return id
}

func (e *env) remaining(doc string, id int64) int64 {
	return e.num("SELECT remaining FROM v_"+doc+"_balance WHERE "+doc+"_id=?", id)
}

func cash(amount int64) M { return M{"method": "cash", "fund_id": 1, "amount": amount} }

func cheque(number string, amount int64) M {
	return M{"method": "check", "amount": amount, "check": M{"number": number, "due_date": "2027-02-01", "bank_name": "ملی"}}
}

func (e *env) receive(more M, parts ...M) int64 {
	e.t.Helper()
	b := M{"doc_date": today, "party_type": "customer", "party_id": e.cust, "parts": parts}
	for k, v := range more {
		b[k] = v
	}
	return int64(e.post("/api/receipts", b, 200)["id"].(float64))
}

func (e *env) event(check int64, body M, status int) {
	e.t.Helper()
	if body["doc_date"] == nil {
		body["doc_date"] = today
	}
	e.post(fmt.Sprintf("/api/checks/%d/event", check), body, status)
}

func (e *env) undo(check int64) {
	e.t.Helper()
	e.post(fmt.Sprintf("/api/checks/%d/undo", check), M{"reason": "اشتباه"}, 200)
}

func TestReceiptSettlesInvoices(t *testing.T) {
	e := setup(t)
	s1, s2 := e.sale("1", 1000), e.sale("2", 500)
	id := e.receive(M{"alloc_type": "sale", "alloc_id": s2}, cash(300), M{"method": "transfer", "fund_id": e.bank, "amount": 400, "tracking_no": "۱۲۳"})
	e.want("invoice 2", e.remaining("sale", s2), 0)
	e.want("customer", e.balance("customer", e.cust), 800)
	auto := e.receive(M{"auto_allocate": true}, cash(700))
	e.want("invoice 1", e.remaining("sale", s1), 300)
	e.books()

	path := fmt.Sprintf("/api/receipts/%d", auto)
	e.api.Do("PUT", path, M{"doc_date": today, "party_type": "customer", "party_id": e.cust, "keep_alloc": true, "parts": []M{cash(200)}}, 400, nil) // no reason
	e.api.Do("PUT", path, M{"doc_date": today, "party_type": "customer", "party_id": e.cust, "keep_alloc": true, "version": 9, "reason": "x", "parts": []M{cash(200)}}, 400, nil)
	e.api.Do("PUT", path, M{"doc_date": today, "party_type": "customer", "party_id": e.cust, "keep_alloc": true, "version": 1, "reason": "مبلغ اشتباه", "parts": []M{cash(200)}}, 200, nil)
	e.want("invoice 1 after edit", e.remaining("sale", s1), 800)
	if d := e.get(path); d["version"].(float64) != 2 || len(d["allocations"].([]any)) != 1 || len(d["journals"].([]any)) != 1 {
		t.Errorf("detail after edit: %v", d)
	}
	e.api.Do("POST", fmt.Sprintf("/api/receipts/%d/void", id), M{"reason": ""}, 400, nil)
	e.post(fmt.Sprintf("/api/receipts/%d/void", id), M{"reason": "اشتباه"}, 200)
	e.post(fmt.Sprintf("/api/receipts/%d/void", id), M{"reason": "اشتباه"}, 400)
	e.want("invoice 2 after void", e.remaining("sale", s2), 300)
	l := e.get("/api/receipts?q=" + "123")
	e.want("found by tracking", int64(l["total"].(float64)), 1)
	e.want("sum without void", int64(e.get("/api/receipts?status=all")["sums"].(M)["amount"].(float64)), 600)
	e.books()
}

func TestCashOpensDrawer(t *testing.T) {
	e, opened := setup(t), make(chan string, 9)
	e.a.OpenDrawer = func(printer string) error { opened <- printer; return errors.New("خاموش است") }
	e.receive(nil, cash(100)) // no drawer set up
	coretest.Must(t, e.a, func(c *core.Ctx) error { return c.SetSetting("drawer_printer", "POS-80") })
	e.receive(nil, M{"method": "transfer", "fund_id": e.bank, "amount": 400})
	id := e.receive(nil, cash(100))
	if p := <-opened; p != "POS-80" {
		t.Error(p)
	}
	e.api.Do("PUT", fmt.Sprintf("/api/receipts/%d", id), M{"doc_date": today, "party_type": "customer", "party_id": e.cust, "version": 1, "reason": "x", "parts": []M{cash(200)}}, 200, nil)
	for e.num("SELECT COUNT(*) FROM system_logs WHERE source='drawer'") == 0 { // the failure is logged, the receipt stays
		time.Sleep(time.Millisecond)
	}
	if len(opened) != 0 {
		t.Error("the drawer opened without new cash:", len(opened))
	}
}

func TestReceiptRules(t *testing.T) {
	e := setup(t)
	s := e.sale("1", 1000)
	other := int64(0)
	coretest.Must(t, e.a, func(c *core.Ctx) (err error) { other, err = c.AddParty("customer", "دیگری"); return })
	bad := func(b M) {
		t.Helper()
		b["doc_date"] = today
		if b["parts"] == nil {
			b["parts"] = []M{cash(10)}
		}
		e.post("/api/receipts", b, 400)
	}
	bad(M{"party_type": "customer", "party_id": other, "alloc_type": "sale", "alloc_id": s})
	bad(M{"party_type": "customer", "party_id": 999})
	bad(M{"party_type": "customer", "party_id": e.cust, "parts": []M{}})
	bad(M{"party_type": "customer", "party_id": e.cust, "parts": []M{{"method": "check", "amount": 10, "check": M{"number": "1", "due_date": "2027-01-01", "sayad_id": "123"}}}})
	bad(M{"purpose": "other", "account_id": e.num("SELECT id FROM accounts WHERE sys_key='ar'")})
	e.receive(M{"purpose": "other", "party_id": 0, "account_id": e.num("SELECT id FROM accounts WHERE sys_key='capital'")}, cash(500))
	// spending the money and then voiding the receipt would leave the cash box below zero
	r := e.receive(nil, cash(400))
	e.post("/api/payments", M{"doc_date": today, "party_type": "supplier", "party_id": e.sup, "parts": []M{cash(800)}}, 200)
	if out := e.post(fmt.Sprintf("/api/receipts/%d/void", r), M{"reason": "x"}, 400); !strings.Contains(out["error"].(string), "منفی") {
		t.Errorf("wrong message %v", out)
	}
	e.want("tracking warning", int64(len(func() []any {
		e.receive(nil, M{"method": "transfer", "fund_id": e.bank, "amount": 5, "tracking_no": "77"})
		var rows []any
		e.api.Do("GET", "/api/treasury/tracking?tracking_no=77", nil, 200, &rows)
		return rows
	}())), 1)
	e.books()
}

func TestDepositUsedForInvoice(t *testing.T) {
	e := setup(t)
	d := e.receive(M{"purpose": "deposit"}, cash(600))
	e.want("deposit", e.account("customer_deposit"), -600)
	s := e.sale("1", 1000)
	e.post(fmt.Sprintf("/api/receipts/%d/allocate", d), M{"alloc_type": "sale", "alloc_id": s}, 200)
	e.want("deposit used", e.account("customer_deposit"), 0)
	e.want("invoice", e.remaining("sale", s), 400)
	e.want("customer", e.balance("customer", e.cust), 400)
	e.books()
	e.post(fmt.Sprintf("/api/receipts/%d/void", d), M{"reason": "x"}, 200)
	e.want("customer after void", e.balance("customer", e.cust), 1000)
	e.books()
}

// useDeposit does what a sale does when it uses a customer's deposit: the entry belongs to the sale.
func (e *env) useDeposit(sale, receipt, amount int64) {
	e.t.Helper()
	p := core.Party{Type: "customer", ID: e.cust}
	coretest.Must(e.t, e.a, func(c *core.Ctx) error {
		if err := c.Allocate("sale", sale, "receipt", receipt, amount); err != nil {
			return err
		}
		_, err := c.Post(core.Entry{Date: today, Desc: "تسویه از پیش‌دریافت", SourceType: "sale", SourceID: sale, Lines: []core.Line{core.Dr("customer_deposit", amount, p), core.Cr("ar", amount, p)}})
		return err
	})
}

func TestUsedDepositIsLocked(t *testing.T) {
	e := setup(t)
	s, other := e.sale("41", 1000), e.sale("42", 500)
	d := e.receive(M{"purpose": "deposit"}, cash(600))
	e.useDeposit(s, d, 400)
	path := fmt.Sprintf("/api/receipts/%d", d)
	refused := func(what string, r M) {
		t.Helper()
		if msg, _ := r["error"].(string); !strings.Contains(msg, "41") {
			t.Errorf("%s: message does not name the invoice: %v", what, r)
		}
	}
	edit := func(more M, amount int64, status int) M {
		t.Helper()
		b := M{"doc_date": today, "party_type": "customer", "party_id": e.cust, "purpose": "deposit", "keep_alloc": true, "parts": []M{cash(amount)}, "reason": "x", "version": e.num("SELECT version FROM receipts WHERE id=?", d)}
		for k, v := range more {
			b[k] = v
		}
		out := M{}
		e.api.Do("PUT", path, b, status, &out)
		return out
	}
	refused("void", e.post(path+"/void", M{"reason": "x"}, 400))
	refused("other invoice", e.post(path+"/allocate", M{"alloc_type": "sale", "alloc_id": other}, 400))
	refused("no invoice", e.post(path+"/allocate", M{"alloc_type": "sale", "alloc_id": 0}, 400))
	refused("amount", edit(nil, 700, 400))
	refused("purpose", edit(M{"purpose": "party"}, 600, 400))
	refused("party", edit(M{"party_type": "supplier", "party_id": e.sup}, 600, 400))
	edit(M{"description": "بیعانهٔ ویلچر"}, 600, 200) // the rest may be corrected
	e.want("invoice", e.remaining("sale", s), 600)
	e.want("deposit left", e.account("customer_deposit"), -200)
	e.books()

	k := e.receive(M{"purpose": "deposit"}, cheque("77", 300))
	e.useDeposit(s, k, 300)
	ch := e.num("SELECT check_id FROM receipts WHERE id=?", k)
	b := M{"action": "bounce", "doc_date": today}
	refused("bounce", e.post(fmt.Sprintf("/api/checks/%d/event", ch), b, 400))
	e.want("cheque still open", e.num("SELECT COUNT(*) FROM checks WHERE id=? AND status='open'", ch), 1)

	// taking the deposits off the invoice, as editing it does, frees them
	coretest.Must(t, e.a, func(c *core.Ctx) error {
		if _, err := c.Tx.Exec("DELETE FROM allocations WHERE doc_type='sale' AND doc_id=?", s); err != nil {
			return err
		}
		p := core.Party{Type: "customer", ID: e.cust}
		_, err := c.Post(core.Entry{Date: today, Desc: "برگشت", SourceType: "sale", SourceID: s, Lines: []core.Line{core.Dr("ar", 700, p), core.Cr("customer_deposit", 700, p)}})
		return err
	})
	e.post(path+"/void", M{"reason": "x"}, 200)
	e.post(fmt.Sprintf("/api/checks/%d/event", ch), b, 200)
	e.want("deposit account", e.account("customer_deposit"), 0)
	e.want("customer", e.balance("customer", e.cust), 1500)
	e.books()
}

func TestReceivedChequeStates(t *testing.T) {
	e := setup(t)
	s := e.sale("1", 1000)
	r := e.receive(M{"alloc_type": "sale", "alloc_id": s}, cheque("11", 900))
	ch := e.num("SELECT check_id FROM receipts WHERE id=?", r)
	e.event(ch, M{"action": "deposit"}, 400) // no bank
	e.event(ch, M{"action": "deposit", "fund_id": e.bank}, 200)
	e.books()
	e.want("in collection", e.account("notes_collect"), 900)
	e.event(ch, M{"action": "deposit", "fund_id": e.bank}, 400)
	e.event(ch, M{"action": "clear"}, 200)
	e.want("bank", e.account("bank"), 900)
	e.books()
	e.undo(ch)
	e.want("bank after undo", e.account("bank"), 0)
	e.event(ch, M{"action": "bounce", "note": "کسر موجودی"}, 200)
	e.want("invoice unpaid again", e.remaining("sale", s), 1000)
	e.want("customer owes", e.balance("customer", e.cust), 1000)
	e.books()
	e.post(fmt.Sprintf("/api/receipts/%d/void", r), M{"reason": "x"}, 400)
	e.post(fmt.Sprintf("/api/receipts/%d/allocate", r), M{"alloc_type": "sale", "alloc_id": s}, 400)
	e.undo(ch)
	e.want("invoice restored", e.remaining("sale", s), 100)
	e.event(ch, M{"action": "bounce"}, 200)
	e.event(ch, M{"action": "reopen"}, 200)
	e.want("invoice on second try", e.remaining("sale", s), 100)
	e.want("notes", e.account("notes_rec"), 900)
	e.books()
	e.undo(ch)
	e.want("invoice after undoing the second try", e.remaining("sale", s), 1000)
	e.event(ch, M{"action": "return"}, 200)
	e.books()
	if l := e.get("/api/checks?status=returned"); l["total"].(float64) != 1 {
		t.Errorf("returned list %v", l)
	}
	e.undo(ch)
	e.undo(ch) // the bounce
	e.undo(ch) // the deposit
	e.want("back in the box", e.account("notes_rec"), 900)
	e.post(fmt.Sprintf("/api/checks/%d/undo", ch), M{"reason": "x"}, 400)
	e.event(ch, M{"action": "clear", "fund_type": "cashbox", "fund_id": 1}, 200)
	e.want("cash", e.account("cash"), 900)
	e.books()
}

func TestEndorsedCheque(t *testing.T) {
	e := setup(t)
	s, p := e.sale("1", 900), e.purchase(2000)
	r := e.receive(M{"alloc_type": "sale", "alloc_id": s}, cheque("11", 900))
	ch := e.num("SELECT check_id FROM receipts WHERE id=?", r)
	pay := func() int64 {
		return int64(e.post("/api/payments", M{"doc_date": today, "party_type": "supplier", "party_id": e.sup, "alloc_type": "purchase", "alloc_id": p, "parts": []M{{"method": "check", "amount": 900, "endorse_check_id": ch}}}, 200)["id"].(float64))
	}
	p1 := pay()
	e.want("purchase", e.remaining("purchase", p), 1100)
	e.event(ch, M{"action": "bounce"}, 200)
	e.want("purchase unpaid", e.remaining("purchase", p), 2000)
	e.want("supplier", e.balance("supplier", e.sup), -2000)
	e.want("customer", e.balance("customer", e.cust), 900)
	e.books()
	e.undo(ch)
	e.want("purchase restored", e.remaining("purchase", p), 1100)
	e.want("sale restored", e.remaining("sale", s), 0)
	e.want("supplier restored", e.balance("supplier", e.sup), -1100)
	e.books()
	// bounced, collected back from the supplier and passed on again: the first payment must stay as it is
	e.event(ch, M{"action": "bounce"}, 200)
	e.event(ch, M{"action": "reopen"}, 200)
	p2 := pay()
	e.post(fmt.Sprintf("/api/payments/%d/void", p1), M{"reason": "x"}, 400)
	e.post(fmt.Sprintf("/api/payments/%d/void", p2), M{"reason": "x"}, 200)
	e.want("supplier at the end", e.balance("supplier", e.sup), -2000)
	e.want("cheque back", e.account("notes_rec"), 900)
	e.books()
}

// A cheque whose own receipt was voided is gone: nothing that happened to it before can be taken back any more.
func TestVoidedChequeStaysVoid(t *testing.T) {
	e := setup(t)
	r := e.receive(nil, cheque("12", 900))
	ch := e.num("SELECT check_id FROM receipts WHERE id=?", r)
	e.event(ch, M{"action": "bounce"}, 200)
	e.event(ch, M{"action": "reopen"}, 200)
	e.post(fmt.Sprintf("/api/receipts/%d/void", r), M{"reason": "x"}, 200)
	if got := e.get(fmt.Sprintf("/api/checks/%d", ch))["can_undo"]; got != false {
		t.Errorf("can_undo = %v", got)
	}
	e.post(fmt.Sprintf("/api/checks/%d/undo", ch), M{"reason": "x"}, 400)
	e.want("customer", e.balance("customer", e.cust), 0)
	e.want("cheques", e.account("notes_rec"), 0)
}

// Money for another account may name a party; a cheque that bounces goes back to that account, not to the party's balance.
func TestBouncedChequeForOtherAccount(t *testing.T) {
	e := setup(t)
	capital := e.num("SELECT id FROM accounts WHERE sys_key='capital'")
	r := e.receive(M{"purpose": "other", "account_id": capital}, cheque("13", 900))
	e.want("capital", e.account("capital"), -900)
	e.event(e.num("SELECT check_id FROM receipts WHERE id=?", r), M{"action": "bounce"}, 200)
	e.want("capital after the bounce", e.account("capital"), 0)
	e.want("customer", e.balance("customer", e.cust), 0)
	e.books()
}

func TestIssuedCheque(t *testing.T) {
	e := setup(t)
	p := e.purchase(1000)
	part := cheque("55", 700)
	part["fund_id"] = e.bank
	id := int64(e.post("/api/payments", M{"doc_date": today, "party_type": "supplier", "party_id": e.sup, "alloc_type": "purchase", "alloc_id": p, "parts": []M{part}}, 200)["id"].(float64))
	ch := e.num("SELECT check_id FROM payments WHERE id=?", id)
	for _, a := range []string{"clear", "bounce", "revoke"} {
		e.event(ch, M{"action": a}, 200)
		e.books()
		if a != "clear" {
			e.want(a+" purchase", e.remaining("purchase", p), 1000)
			e.want(a+" supplier", e.balance("supplier", e.sup), -1000)
		} else {
			e.want("bank", e.account("bank"), -700)
		}
		e.undo(ch)
		e.want(a+" undone", e.remaining("purchase", p), 300)
		e.want("notes payable", e.account("notes_pay"), -700)
		e.books()
	}
	e.api.Do("PUT", fmt.Sprintf("/api/checks/%d", ch), M{"number": "56", "due_date": "2027-03-01", "reason": "شماره اشتباه"}, 200, nil)
	cal := e.get("/api/checks/calendar?from=2027-02-20&to=2027-03-20")
	e.want("calendar", int64(len(cal["days"].([]any))), 1)
	e.post(fmt.Sprintf("/api/payments/%d/void", id), M{"reason": "x"}, 200)
	e.want("supplier", e.balance("supplier", e.sup), -1000)
	e.books()
}

func TestFunds(t *testing.T) {
	e := setup(t)
	box := e.post("/api/funds", M{"fund_type": "cashbox", "name": "دوم", "opening_amount": 1000, "opening_date": "2026-12-01"}, 200)["id"]
	bank := e.post("/api/funds", M{"fund_type": "bank", "name": "صادرات", "opening_amount": 5000, "opening_date": "2026-12-01", "opening_account": "capital"}, 200)["id"]
	e.want("cash box 2 and bank 2 share an id", int64(box.(float64)), int64(bank.(float64)))
	e.api.Do("PUT", fmt.Sprintf("/api/funds/cashbox/%v", box), M{"name": "صندوق دوم", "opening_amount": 1500, "opening_date": "2026-12-02"}, 200, nil)
	e.want("opening", e.account("opening"), -1500)
	e.want("capital", e.account("capital"), -5000)
	e.post("/api/funds", M{"fund_type": "bank", "name": "بد", "sheba": "IR12"}, 400)
	tr := M{"doc_date": today, "from_type": "bank", "from_id": bank, "to_type": "cashbox", "to_id": box, "amount": 2000, "fee": 50}
	id := e.post("/api/fund-transfers", tr, 200)["id"]
	e.want("fee", e.account("exp_bank_fee"), 50)
	tr["amount"], tr["fee"], tr["reason"] = 1000, 0, "مبلغ"
	e.api.Do("PUT", fmt.Sprintf("/api/fund-transfers/%v", id), tr, 200, nil)
	e.books()
	st := e.get(fmt.Sprintf("/api/funds/cashbox/%v/statement?from=2026-12-03", box))
	e.want("statement opening", int64(st["opening"].(float64)), 1500)
	e.want("statement closing", int64(st["closing"].(float64)), 2500)
	e.want("reversed pair hidden", int64(st["total"].(float64)), 1)
	e.want("running balance", int64(st["rows"].([]any)[0].(M)["balance"].(float64)), 2500)
	e.api.Do("DELETE", fmt.Sprintf("/api/funds/bank/%v", bank), nil, 400, nil)
	e.post(fmt.Sprintf("/api/fund-transfers/%v/void", id), M{"reason": "x"}, 200)
	e.post(fmt.Sprintf("/api/fund-transfers/%v/void", id), M{"reason": "x"}, 400)
	tr["to_type"], tr["to_id"] = "bank", bank
	e.post("/api/fund-transfers", tr, 400)
	e.api.Do("DELETE", fmt.Sprintf("/api/funds/bank/%d", e.bank), nil, 200, nil)
	e.books()
}

func TestExpenses(t *testing.T) {
	e := setup(t)
	e.receive(nil, cash(10_000))
	cat := e.post("/api/expense-categories", M{"name": "تبلیغات", "kind": "expense"}, 200)
	if code := e.num("SELECT code FROM accounts WHERE id=?", cat["account_id"]); code != 7108 {
		t.Errorf("new account code %d", code)
	}
	e.post("/api/expense-categories", M{"name": "تبلیغات", "kind": "expense"}, 400)
	id := e.post("/api/expenses", M{"doc_date": today, "category_id": cat["id"], "amount": 3000, "fund_type": "cashbox", "fund_id": 1}, 200)["id"]
	e.post("/api/expenses", M{"items": []M{{"doc_date": today, "category_id": 1, "amount": 100, "fund_type": "cashbox", "fund_id": 1}, {"doc_date": "2026-11-25", "category_id": 1, "amount": 200, "fund_type": "bank", "fund_id": e.bank}}}, 200)
	income := e.num("SELECT id FROM expense_categories WHERE kind='income'")
	e.post("/api/expenses", M{"doc_date": today, "category_id": income, "amount": 5, "fund_type": "cashbox", "fund_id": 1}, 400)
	e.post("/api/incomes", M{"doc_date": today, "category_id": income, "amount": 70, "fund_type": "cashbox", "fund_id": 1}, 200)
	e.api.Do("PUT", fmt.Sprintf("/api/expenses/%v", id), M{"doc_date": today, "category_id": cat["id"], "amount": 2500, "fund_type": "cashbox", "fund_id": 1, "reason": "x", "version": 1}, 200, nil)
	e.want("cash", e.account("cash"), 10_000-2500-100+70)
	rep := e.get("/api/expenses/report?year=1405")
	e.want("report", int64(rep["total"].(float64)), 2800)
	e.want("month dey", int64(rep["months"].([]any)[9].(float64)), 2600)
	e.post(fmt.Sprintf("/api/expenses/%v/void", id), M{"reason": "x"}, 200)
	e.want("list sum", int64(e.get("/api/expenses")["sums"].(M)["amount"].(float64)), 300)
	out := M{}
	e.api.Do("DELETE", fmt.Sprintf("/api/expense-categories/%v", cat["id"]), nil, 200, &out)
	if out["deleted"] != false {
		t.Error("a used category must only be switched off")
	}
	e.books()
}

func TestShifts(t *testing.T) {
	e := setup(t)
	coretest.Must(t, e.a, func(c *core.Ctx) error {
		for u, r := range map[string]string{"ali": "seller", "sara": "cashier"} {
			if _, err := c.AddUser(u, r, nil); err != nil {
				return err
			}
		}
		return nil
	})
	ali, sara := coretest.Login(t, e.a, "ali", "secret1"), coretest.Login(t, e.a, "sara", "secret1")
	var sh M
	ali.Do("POST", "/api/shifts", M{"cashbox_id": 1, "opening_amount": 500}, 200, &sh) // the books say 0
	e.want("found money", e.account("cash_over"), -500)
	sara.Do("POST", "/api/shifts", M{"cashbox_id": 1, "opening_amount": 500}, 400, nil)
	e.receive(nil, cash(1000))
	path := fmt.Sprintf("/api/shifts/%v", sh["id"])
	sara.Do("GET", path, nil, 404, nil)
	sara.Do("POST", path+"/close", M{"counted_amount": 1}, 404, nil)
	var d M
	ali.Do("GET", path, nil, 200, &d)
	e.want("expected", int64(d["expected_amount"].(float64)), 1500)
	ali.Do("POST", path+"/close", M{}, 400, nil)
	ali.Do("POST", path+"/close", M{"counted_amount": 1450}, 200, &d)
	e.want("difference", int64(d["difference"].(float64)), -50)
	e.want("short", e.account("cash_short"), 50)
	e.want("cash", e.account("cash"), 1450)
	e.books()
	ali.Do("POST", path+"/reopen", M{"reason": "x"}, 403, nil)
	e.post(path+"/reopen", M{"reason": "شمارش اشتباه"}, 200)
	ali.Do("POST", path+"/close", M{"counted_amount": 1500}, 200, nil)
	e.want("short after recount", e.account("cash_short"), 0)
	e.receive(nil, cash(1))
	e.post(path+"/reopen", M{"reason": "x"}, 400)
	sara.Do("GET", "/api/shifts", nil, 200, &d)
	e.want("others' shifts", int64(d["total"].(float64)), 0)
	e.books()
}

func TestInstallments(t *testing.T) {
	e := setup(t)
	coretest.Must(t, e.a, func(c *core.Ctx) error { return c.SetSetting("late_fee_rate", "10") }) // 0.1% per day
	s := e.sale("7", 3000_000, "2026-12-16", "2027-01-16", "2027-02-16")
	i := e.num("SELECT MIN(id) FROM installments")
	l := e.get("/api/installments?status=overdue")["rows"].([]any)
	if len(l) != 1 || l[0].(M)["suggested_fee"].(float64) != 10_000 || l[0].(M)["days_late"].(float64) != 10 {
		t.Fatalf("overdue list %v", l)
	}
	pay := func(items []M, status int, parts ...M) M {
		t.Helper()
		return e.post("/api/installments/pay", M{"doc_date": today, "items": items, "parts": parts}, status)
	}
	pay([]M{{"id": i, "amount": 1000_000}}, 400, cash(5))
	pay([]M{{"id": i, "amount": 1000_001}}, 400, cash(1000_001))
	// first installment with its fee and half of the second, half in cash and half by cheque
	out := pay([]M{{"id": i, "amount": 1000_000, "late_fee": 10_000}, {"id": i + 1, "amount": 500_000}}, 200, cash(510_000), cheque("9", 1000_000))
	e.want("sale", e.remaining("sale", s), 1500_000)
	e.want("customer", e.balance("customer", e.cust), 1500_000)
	e.want("fee income", e.account("late_fee_income"), -10_000)
	e.want("first paid", e.num("SELECT paid FROM installments WHERE id=? AND status='paid'", i), 1000_000)
	e.books()
	ch := e.num("SELECT MAX(id) FROM checks")
	check := func(what string, fee int64) {
		t.Helper()
		e.want(what+": fee", e.account("late_fee_income"), -fee)
		e.want(what+": customer and invoice agree", e.balance("customer", e.cust), e.remaining("sale", s))
		e.want(what+": installments and invoice agree", e.num("SELECT SUM(amount-paid) FROM installments"), e.remaining("sale", s))
		e.books()
	}
	e.event(ch, M{"action": "bounce"}, 200)
	e.want("only the cash is left", e.remaining("sale", s), 2490_000)
	check("bounced", 0)
	e.undo(ch)
	check("undone", 10_000)
	e.event(ch, M{"action": "bounce"}, 200)
	e.event(ch, M{"action": "reopen"}, 200)
	check("reopened", 10_000)
	// the cash receipt gets another date and method: everything it paid stays paid
	first := fmt.Sprintf("/api/receipts/%v", out["id"])
	e.api.Do("PUT", first, M{"doc_date": "2026-12-20", "party_type": "customer", "party_id": e.cust, "keep_alloc": true, "reason": "کارت بود", "parts": []M{{"method": "transfer", "fund_id": e.bank, "amount": 510_000}}}, 200, nil)
	check("edited", 10_000)
	e.want("sale after edit", e.remaining("sale", s), 1500_000)
	for _, id := range out["ids"].([]any) {
		e.post(fmt.Sprintf("/api/installments/payments/%v/void", id), M{"reason": "x"}, 200)
	}
	check("voided", 0)
	e.want("all open", e.num("SELECT COUNT(*) FROM installments WHERE status='open' AND paid=0"), 3)
	// an ordinary receipt for the invoice pays its installments too, oldest first
	r := e.receive(M{"auto_allocate": true}, cash(1200_000))
	e.want("second partly", e.num("SELECT paid FROM installments WHERE id=?", i+1), 200_000)
	e.post(fmt.Sprintf("/api/receipts/%d/void", r), M{"reason": "x"}, 200)
	check("plain receipt voided", 0)
}

func TestBranchAndPermissions(t *testing.T) {
	e := setup(t)
	var b2, box2 int64
	coretest.Must(t, e.a, func(c *core.Ctx) (err error) {
		if b2, err = c.Tx.Insert("branches", M{"name": "دوم"}); err != nil {
			return err
		}
		if box2, err = c.Tx.Insert("cashboxes", M{"name": "صندوق ۲", "branch_id": b2}); err != nil {
			return err
		}
		if _, err = c.AddUser("reza", "accountant", &b2); err != nil {
			return err
		}
		_, err = c.AddUser("ali", "seller", nil)
		return err
	})
	r := e.receive(nil, cheque("1", 100))
	ch := e.num("SELECT check_id FROM receipts WHERE id=?", r)
	reza, ali := coretest.Login(t, e.a, "reza", "secret1"), coretest.Login(t, e.a, "ali", "secret1")
	reza.Do("GET", fmt.Sprintf("/api/receipts/%d", r), nil, 403, nil)
	reza.Do("POST", fmt.Sprintf("/api/receipts/%d/void", r), M{"reason": "x"}, 403, nil)
	reza.Do("GET", fmt.Sprintf("/api/checks/%d", ch), nil, 403, nil)
	reza.Do("POST", fmt.Sprintf("/api/checks/%d/event", ch), M{"action": "bounce", "doc_date": today}, 403, nil)
	reza.Do("GET", "/api/funds/cashbox/1/statement", nil, 403, nil)
	for _, p := range []string{"receipts", "checks", "fund-transfers", "expenses"} {
		var l M
		reza.Do("GET", "/api/"+p, nil, 200, &l)
		e.want(p+" of another branch", int64(l["total"].(float64)), 0)
	}
	reza.Do("POST", "/api/receipts", M{"doc_date": today, "party_type": "customer", "party_id": e.cust, "parts": []M{cash(5)}}, 403, nil)
	reza.Do("POST", "/api/receipts", M{"doc_date": today, "party_type": "customer", "party_id": e.cust, "parts": []M{{"method": "cash", "fund_id": box2, "amount": 5}}}, 200, nil)
	for _, p := range []string{"receipts", "payments", "funds", "checks", "expenses", "installments", "fund-transfers"} {
		ali.Do("GET", "/api/"+p, nil, 403, nil)
	}
	ali.Do("POST", "/api/receipts", M{}, 403, nil)

	// a receipt that names no branch belongs to the one of its cash box
	e.want("branch of the receipt", e.num("SELECT branch_id FROM receipts WHERE id=?", e.receive(nil, M{"method": "cash", "fund_id": box2, "amount": 5})), b2)
	// money between the cashboxes of two branches: each branch's own ledger stays right
	branch := func(key string, id int64) int64 {
		return e.num("SELECT COALESCE(SUM(l.debit-l.credit),0) FROM journal_lines l JOIN journal_entries x ON x.id=l.entry_id JOIN accounts a ON a.id=l.account_id WHERE a.sys_key=? AND x.branch_id=?", key, id)
	}
	e.receive(nil, cash(1000))
	cash1, cash2 := branch("cash", 1), branch("cash", b2)
	tr := M{"doc_date": today, "from_type": "cashbox", "from_id": 1, "to_type": "cashbox", "to_id": box2, "amount": 100, "fee": 10}
	id := e.post("/api/fund-transfers", tr, 200)["id"]
	e.want("branch 1 cash", branch("cash", 1), cash1-110)
	e.want("branch 2 cash", branch("cash", b2), cash2+100)
	e.want("branch 1 is owed", branch("inter_branch", 1), 100)
	e.want("branch 2 owes", branch("inter_branch", b2), -100)
	e.post(fmt.Sprintf("/api/fund-transfers/%v/void", id), M{"reason": "x"}, 200)
	e.want("branch 1 voided", branch("cash", 1)+branch("inter_branch", 1), cash1)
	e.want("branch 2 voided", branch("cash", b2)+branch("inter_branch", b2), cash2)
	e.api.Do("PUT", fmt.Sprintf("/api/funds/cashbox/%d", box2), M{"fund_type": "cashbox", "name": "صندوق ۲", "branch_id": 1}, 400, nil)
	e.books()
}
