// Package catalog covers products with their prices, barcodes and units, the reference lists around them,
// bulk price changes and the import of an Excel price list.
package catalog

import (
	"tebyar/internal/core"
)

type M = core.M

func Register(a *core.App) {
	a.Handle("GET /api/products", "products.view", listProducts)
	a.Handle("GET /api/products/{id}", "products.view", getProduct)
	a.Handle("POST /api/products", "products.edit", postProduct)
	a.Handle("PUT /api/products/{id}", "products.edit", putProduct)
	a.Handle("DELETE /api/products/{id}", "products.delete", deleteProduct)
	a.Handle("POST /api/products/{id}/active", "products.edit", setActive)
	a.Handle("GET /api/products/{id}/prices", "products.view", priceHistory)
	a.Handle("GET /api/products/{id}/purchases", "purchases.view", purchaseHistory)
	a.Handle("GET /api/products/{id}/sales", "sales.view", salesHistory)
	a.Handle("POST /api/products/barcodes", "products.edit", makeBarcodes)
	a.Handle("POST /api/products/bulk-price", "products.edit", bulkPrice)
	a.Handle("GET /api/products/import/template", "products.edit", importTemplate)
	a.Handle("POST /api/products/import", "products.edit", importApply)
	// These only calculate. Raw, because Handle would keep each large answer in idempotency_keys.
	a.HandleRaw("POST /api/products/bulk-price/preview", "products.edit", calculate(bulkPricePreview))
	a.HandleRaw("POST /api/products/import/read", "products.edit", calculate(importRead))
	a.HandleRaw("POST /api/products/import/guess", "products.edit", calculate(importGuess))
	a.HandleRaw("POST /api/products/import/preview", "products.edit", calculate(importPreview))
	for i := range refs {
		registerRef(a, &refs[i])
	}
}

// calculate runs a handler in its own transaction, for HandleRaw.
func calculate(fn core.Handler) core.Handler {
	return func(c *core.Ctx) (v any, err error) {
		err = c.App.Do(c.User.ID, func(d *core.Ctx) error {
			d.R = c.R
			v, err = fn(d)
			return err
		})
		return v, err
	}
}
