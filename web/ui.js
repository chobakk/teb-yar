// UI kit. Pages import everything from here; see docs/CONTRACT.md and the comment above each export in ui/*.js.
export { state, can, fmt, jalali, norm, latin, amountInWords, numberInWords, moneyUnit, plainValue } from './ui/format.js';
export { h, svg, icon, button, go, modal, confirmBox, toast, busy, menu, popover, tabs, card, statTile, badge, toolbar, pageHead, emptyState, errorPanel, enterNext, onScan, scanLimits } from './ui/dom.js';
export { api, ApiError, newRequestId, lookup, clearLookups, applySettings, searchProducts, searchCustomers, searchSuppliers } from './ui/api.js';
export { textInput, textArea, moneyInput, qtyInput, percentInput, numberInput, dateInput, select, checkbox, picker, field, form, filterBar, dateRange } from './ui/fields.js';
export { dataTable } from './ui/table.js';
export { barChart, lineChart, donut } from './ui/charts.js';
export { printHTML, letterhead, printHeader, plainTable, logoUrl, exportXLSX, exportCSV, barcodeSVG } from './ui/print.js';
export { attachmentsBox, historyBox, paymentEditor } from './ui/blocks.js';
