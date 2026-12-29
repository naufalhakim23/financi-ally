package scan

import (
	"errors"
	"strings"
	"testing"
)

// A shop receipt as a .eml: quoted-printable text part, an HTML twin, and an
// attachment that must not be read.
const multipartEML = "From: =?UTF-8?Q?Tokopedia?= <noreply@tokopedia.com>\r\n" +
	"Date: Mon, 28 Dec 2026 10:00:00 +0700\r\n" +
	"Subject: Pembayaran berhasil\r\n" +
	"MIME-Version: 1.0\r\n" +
	"Content-Type: multipart/mixed; boundary=\"outer\"\r\n\r\n" +
	"--outer\r\n" +
	"Content-Type: multipart/alternative; boundary=\"alt\"\r\n\r\n" +
	"--alt\r\n" +
	"Content-Type: text/plain; charset=utf-8\r\n" +
	"Content-Transfer-Encoding: quoted-printable\r\n\r\n" +
	"Total pembayaran Rp125.000 =3D lunas, terima kasih atas pesanan yang sangat=\r\n panjang\r\n" +
	"--alt\r\n" +
	"Content-Type: text/html; charset=utf-8\r\n\r\n" +
	"<p>HTML twin</p>\r\n" +
	"--alt--\r\n" +
	"--outer\r\n" +
	"Content-Type: text/plain\r\n" +
	"Content-Disposition: attachment; filename=\"invoice.txt\"\r\n\r\n" +
	"ATTACHMENT\r\n" +
	"--outer--\r\n"

// A bank alert with only base64 HTML.
const htmlEML = "From: BCA <bca@bca.co.id>\r\n" +
	"Subject: Transfer\r\n" +
	"Content-Type: text/html; charset=utf-8\r\n" +
	"Content-Transfer-Encoding: base64\r\n\r\n" +
	"PGh0bWw+PHN0eWxlPnB7Y29sb3I6cmVkfTwvc3R5bGU+PGJvZHk+PHA+VHJhbnNmZXIgUnAg\r\n" +
	"NTAuMDAwICZhbXA7IGJlcmhhc2lsPC9wPjwvYm9keT48L2h0bWw+\r\n"

func TestEmailText(t *testing.T) {
	got, err := EmailText(multipartEML)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"From: Tokopedia <noreply@tokopedia.com>", "Subject: Pembayaran berhasil", "Rp125.000 = lunas", "sangat panjang"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	if strings.Contains(got, "ATTACHMENT") || strings.Contains(got, "HTML twin") {
		t.Errorf("read the attachment or the HTML twin:\n%s", got)
	}

	got, err = EmailText(htmlEML)
	if err != nil || !strings.HasSuffix(got, "\nTransfer Rp 50.000 & berhasil") || strings.Contains(got, "color") {
		t.Fatalf("html: %q %v", got, err)
	}

	// Pasted text with header-like lines isn't an email; keep all of it.
	paste := "Tanggal: 29 Des 2026\nJumlah: Rp50.000\n\nTransfer ke BUDI berhasil"
	if got, _ := EmailText(paste); got != paste {
		t.Fatalf("paste changed: %q", got)
	}
	for _, bad := range []string{"  \n ", strings.Repeat("x", 1<<20+1)} {
		if _, err := EmailText(bad); !errors.Is(err, ErrNoText) {
			t.Fatalf("accepted %d bytes: %v", len(bad), err)
		}
	}
}
