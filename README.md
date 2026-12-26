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
gh release create v1.2.3 dist/TebYar.exe --repo chobakk/teb-yar-release --title "طب یار 1.2.3" --notes "چه چیزی عوض شد"
```

سورس در همین مخزن خصوصی می‌ماند. مخزن [teb-yar-release](https://github.com/chobakk/teb-yar-release) عمومی است و فقط فایل برنامه را دارد؛ برنامه نسخه جدید را از Releases همان مخزن پیدا می‌کند. نام فایل باید `TebYar.exe` بماند. نسخه آزمایشی را با `--prerelease` بسازید تا به کاربران پیشنهاد نشود.
