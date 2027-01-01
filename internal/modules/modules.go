// Package modules wires every feature module into the application. A new module is added here and in web/app.js.
package modules

import (
	"tebyar/internal/accounting"
	"tebyar/internal/admin"
	"tebyar/internal/catalog"
	"tebyar/internal/core"
	"tebyar/internal/inventory"
	"tebyar/internal/parties"
	"tebyar/internal/purchases"
	"tebyar/internal/report"
	"tebyar/internal/reports"
	"tebyar/internal/sales"
	"tebyar/internal/treasury"
)

func RegisterAll(a *core.App) {
	for _, r := range []func(*core.App){catalog.Register, inventory.Register, sales.Register, purchases.Register, parties.Register, treasury.Register, accounting.Register, reports.Register, report.Register, admin.Register} {
		r(a)
	}
	a.HandleRaw("POST /api/import/sheets", "products.edit|customers.edit|suppliers.edit", sheets)
}
