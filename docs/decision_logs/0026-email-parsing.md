# 0026: email parsing

Bank, e-wallet and shop emails ("Transfer berhasil", "Pembayaran berhasil")
go through the picture parser (0025) and the same review screen. Paste the
text, or upload the whole `.eml`.

- **Same endpoint:** `POST /accounts/{id}/scan` now takes `text` as well as
  `image`. Same model, prompt (widened to emails), daily limit, stand-in and
  review; text costs one scan like a picture.
- **.eml handling** (`backend/internal/scan/email.go`, stdlib only:
  `net/mail`, `mime/multipart`, `quotedprintable`, `base64`): From, Date and
  Subject are kept (the Date header is the fallback transaction date), then
  the first `text/plain` part, or the `text/html` part with style/script
  dropped and tags stripped. Attachments are skipped.
- **Pasted text** is only treated as an email if it parses as one *and* has a
  From or Subject header, so a paste like "Tanggal: …\nJumlah: …" is kept
  whole instead of being eaten as headers.
- **Limits:** 1 MB in, 20,000 characters to the model. Charset is assumed
  UTF-8; add `golang.org/x/text` if a bank still sends ISO-8859-1.
- **Out of scope (later):** a real forwarding address with inbound mail.
- Not tested: a real-key run against Claude, and real bank emails.
