// Package reports holds the dashboard, the end-of-month report, the report centre and the notifications.
// Every profit and expense figure comes from the journal, so it equals the income statement.
package reports

import "tebyar/internal/core"

func Register(a *core.App) {
	a.Handle("GET /api/reports", "reports.view", catalogue)
	a.Handle("GET /api/reports/month", profitPerm, monthReport)
	a.Handle("GET /api/reports/{key}", "reports.view", runReport)
	a.Handle("GET /api/dashboard", "dashboard.view", dashboard)
	a.Handle("GET /api/dashboard/series", "dashboard.view", dashboardSeries)
	registerNotifications(a)
}
