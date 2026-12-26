package desktop

import (
	"fmt"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	winspool             = windows.NewLazySystemDLL("winspool.drv")
	procEnumPrinters     = winspool.NewProc("EnumPrintersW")
	procOpenPrinter      = winspool.NewProc("OpenPrinterW")
	procClosePrinter     = winspool.NewProc("ClosePrinter")
	procStartDocPrinter  = winspool.NewProc("StartDocPrinterW")
	procEndDocPrinter    = winspool.NewProc("EndDocPrinter")
	procStartPagePrinter = winspool.NewProc("StartPagePrinter")
	procEndPagePrinter   = winspool.NewProc("EndPagePrinter")
	procWritePrinter     = winspool.NewProc("WritePrinter")
)

type printerInfo4 struct {
	name, server *uint16
	attributes   uint32
}

// Printers lists the installed printers by name.
func Printers() ([]string, error) {
	const localAndConnections, level = 2 | 4, 4
	var size, count uint32
	procEnumPrinters.Call(localAndConnections, 0, level, 0, 0, uintptr(unsafe.Pointer(&size)), uintptr(unsafe.Pointer(&count)))
	if size == 0 {
		return nil, nil
	}
	buf := make([]printerInfo4, uintptr(size)/unsafe.Sizeof(printerInfo4{})+1) // the names lie behind the records in the same block
	ok, _, err := procEnumPrinters.Call(localAndConnections, 0, level, uintptr(unsafe.Pointer(&buf[0])), uintptr(size), uintptr(unsafe.Pointer(&size)), uintptr(unsafe.Pointer(&count)))
	if ok == 0 {
		return nil, err
	}
	names := make([]string, count)
	for i := range names {
		names[i] = windows.UTF16PtrToString(buf[i].name)
	}
	return names, nil
}

// drawerPulse is the ESC/POS command "generate pulse" for both connector pins a drawer may use.
var drawerPulse = []byte{0x1b, 'p', 0, 25, 250, 0x1b, 'p', 1, 25, 250}

// OpenDrawer opens the cash drawer connected to a receipt printer.
func OpenDrawer(printer string) error {
	fail := func(err error) error {
		return fmt.Errorf("فرمان باز کردن کشو به چاپگر «%s» نرسید: %w", printer, err)
	}
	name, err := windows.UTF16PtrFromString(printer)
	if err != nil {
		return fail(err)
	}
	var handle uintptr
	if ok, _, err := procOpenPrinter.Call(uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(&handle)), 0); ok == 0 {
		return fail(err)
	}
	defer procClosePrinter.Call(handle)
	title, _ := windows.UTF16PtrFromString("TebYar")
	raw, _ := windows.UTF16PtrFromString("RAW")
	doc := struct{ name, file, datatype *uint16 }{title, nil, raw}
	if ok, _, err := procStartDocPrinter.Call(handle, 1, uintptr(unsafe.Pointer(&doc))); ok == 0 {
		return fail(err)
	}
	defer procEndDocPrinter.Call(handle)
	if ok, _, err := procStartPagePrinter.Call(handle); ok == 0 {
		return fail(err)
	}
	defer procEndPagePrinter.Call(handle)
	var written uint32
	if ok, _, err := procWritePrinter.Call(handle, uintptr(unsafe.Pointer(&drawerPulse[0])), uintptr(len(drawerPulse)), uintptr(unsafe.Pointer(&written))); ok == 0 || int(written) != len(drawerPulse) {
		return fail(err)
	}
	return nil
}
