# طب یار

برنامه فروش، انبار و حسابداری برای فروشگاه تجهیزات پزشکی. روی ویندوز و بدون اینترنت کار می‌کند. کل برنامه یک فایل `TebYar.exe` است و اطلاعات در یک فایل `TebYar.db` کنار آن می‌ماند.

*Sales, stock and accounting for a medical equipment shop. One Windows exe, one SQLite file, Persian interface.*

| سند | برای چه کسی |
|---|---|
| [راهنمای نصب](docs/راهنمای-نصب.md) | صاحب فروشگاه: نصب، پشتیبان، به‌روزرسانی |
| راهنمای داخل برنامه، صفحه `#/help` | کاربر: کارهای روزانه |
| [docs/CONTRACT.md](docs/CONTRACT.md) | برنامه‌نویس: قراردادهای کد |
| [docs/API.md](docs/API.md) و [docs/DATABASE.md](docs/DATABASE.md) | برنامه‌نویس: مسیرهای HTTP و جدول‌ها |

## اجرا هنگام توسعه

Go لازم است؛ نسخه آن در `go.mod` نوشته شده است. رابط کاربری ES module ساده است و npm و مرحله ساخت ندارد.

```sh
go run ./cmd/tebyar -db /tmp/x.db -demo -port 47811 -web web
```

`-demo` پایگاه خالی را با اطلاعات نمونه پر می‌کند (ورود: `admin` / `secret1`). با `-web web` هر تغییر در پوشه `web` با تازه کردن صفحه دیده می‌شود.

## تست

```sh
go vet ./...
go test ./...
node --test web/
```

اگر مسیر یا جدول تازه‌ای بسازید، تست می‌گوید در `docs/API.md` یا `docs/DATABASE.md` چه کم است. اگر نام دکمه‌ای را عوض کنید، تست می‌گوید در راهنما هم باید عوض شود.

## ساخت و انتشار

```sh
build/build.sh 1.2.3        # dist/TebYar.exe روی هر سیستمی که Go دارد
git tag v1.2.3 && git push origin v1.2.3
```

با رسیدن تگ، GitHub Actions تست‌ها را اجرا می‌کند و `TebYar.exe` و `TebYar.exe.sha256` را در Releases می‌گذارد. برنامه نسخه جدید را از همان‌جا پیدا می‌کند. تگی مثل `v1.2.0-rc.1` نسخه آزمایشی است و به کاربران پیشنهاد نمی‌شود.
