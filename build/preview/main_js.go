// The online preview: the whole program inside a browser page. The database is a sample held in memory,
// so nothing is saved and nobody else sees what is typed.
package main

import (
	"bytes"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"syscall/js"

	"github.com/ncruces/go-sqlite3"
	"github.com/ncruces/go-sqlite3/driver"
	"github.com/ncruces/go-sqlite3/vfs/memdb"

	"tebyar/internal/core"
	"tebyar/internal/modules"
)

func main() {
	core.HashIterations = 1000
	core.OpenDB = func(string) (*sql.DB, error) {
		return driver.Open("file:/demo.db?vfs=memdb&_txlock=immediate&_pragma=foreign_keys(1)", func(c *sqlite3.Conn) error {
			return c.CreateCollation("FA", func(a, b []byte) int { return core.CompareFA(string(a), string(b)) })
		})
	}
	js.Global().Set("tebyarOpen", async(func(args []js.Value) (any, error) {
		memdb.Create("demo.db", take(args[0]))
		a, err := core.Open("demo.db")
		if err != nil {
			return nil, err
		}
		a.Version = args[1].String()
		modules.RegisterAll(a)
		h := a.Server(http.NotFoundHandler())
		js.Global().Set("tebyarRequest", async(func(args []js.Value) (any, error) { return serve(h, args) }))
		return nil, nil
	}))
	js.Global().Call("tebyarReady")
	select {}
}

func take(v js.Value) []byte {
	b := make([]byte, v.Length())
	js.CopyBytesToGo(b, v)
	return b
}

// serve(method, path, {header: value}, Uint8Array) answers [status, {header: value}, Uint8Array].
func serve(h http.Handler, args []js.Value) (any, error) {
	r, err := http.NewRequest(args[0].String(), "http://127.0.0.1"+args[1].String(), bytes.NewReader(take(args[3])))
	if err != nil {
		return nil, err
	}
	r.RemoteAddr = "127.0.0.1:1"
	keys := js.Global().Get("Object").Call("keys", args[2])
	for i := range keys.Length() {
		r.Header.Set(keys.Index(i).String(), args[2].Get(keys.Index(i).String()).String())
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	head := map[string]any{}
	for k := range w.Header() {
		head[k] = w.Header().Get(k)
	}
	body := js.Global().Get("Uint8Array").New(w.Body.Len())
	js.CopyBytesToJS(body, w.Body.Bytes())
	return []any{w.Code, head, body}, nil
}

// async runs fn on its own goroutine and gives JavaScript a Promise.
func async(fn func([]js.Value) (any, error)) js.Func {
	return js.FuncOf(func(_ js.Value, args []js.Value) any {
		return js.Global().Get("Promise").New(js.FuncOf(func(_ js.Value, p []js.Value) any {
			go func() {
				if v, err := fn(args); err != nil {
					p[1].Invoke(err.Error())
				} else {
					p[0].Invoke(v)
				}
			}()
			return nil
		}))
	})
}
