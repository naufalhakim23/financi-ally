package scan

import (
	"encoding/base64"
	"fmt"
	"html"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net/mail"
	"regexp"
	"strings"
)

// MaxTextRunes is what reaches the model. A bank or shop notification is a
// few hundred words; the rest of a long email is footer.
const MaxTextRunes = 20000

var (
	htmlDrop = regexp.MustCompile(`(?is)<(style|script|head)\b.*?</(style|script|head)>`)
	htmlTag  = regexp.MustCompile(`(?s)<[^>]*>`)
)

// EmailText turns pasted text or a whole .eml into plain text for the model:
// From, Date and Subject, then the text part (or the HTML part with its tags
// dropped). Text that isn't an email is used as it is.
func EmailText(raw string) (string, error) {
	if len(raw) > 1<<20 {
		return "", ErrNoText
	}
	raw = strings.TrimPrefix(raw, "\ufeff")
	out := raw
	if msg, err := mail.ReadMessage(strings.NewReader(raw)); err == nil && (msg.Header.Get("From") != "" || msg.Header.Get("Subject") != "") {
		plain, htm := bodyText(msg.Header.Get("Content-Type"), msg.Header.Get("Content-Transfer-Encoding"), msg.Body, 0)
		if plain == "" {
			plain = stripHTML(htm)
		}
		var b strings.Builder
		dec := new(mime.WordDecoder)
		for _, h := range []string{"From", "Date", "Subject"} {
			v := msg.Header.Get(h)
			if d, err := dec.DecodeHeader(v); err == nil {
				v = d
			}
			if v != "" {
				fmt.Fprintf(&b, "%s: %s\n", h, v)
			}
		}
		b.WriteString("\n" + plain)
		out = b.String()
	}
	out = strings.TrimSpace(out)
	if out == "" {
		return "", ErrNoText
	}
	if r := []rune(out); len(r) > MaxTextRunes {
		out = string(r[:MaxTextRunes])
	}
	return out, nil
}

// bodyText returns the first text/plain and text/html parts, skipping
// attachments. ponytail: charset is assumed UTF-8 (or ASCII); add
// golang.org/x/text decoding if a bank still sends ISO-8859-1.
func bodyText(ctype, enc string, r io.Reader, depth int) (plain, htm string) {
	mt, params, err := mime.ParseMediaType(ctype)
	if err != nil {
		mt = "text/plain"
	}
	switch {
	case strings.HasPrefix(mt, "multipart/") && depth < 5:
		mr := multipart.NewReader(r, params["boundary"])
		for {
			p, err := mr.NextPart()
			if err != nil {
				return plain, htm
			}
			if d, _, _ := mime.ParseMediaType(p.Header.Get("Content-Disposition")); d == "attachment" {
				continue
			}
			// NextPart already undid quoted-printable and dropped the header.
			pp, ph := bodyText(p.Header.Get("Content-Type"), p.Header.Get("Content-Transfer-Encoding"), p, depth+1)
			if plain == "" {
				plain = pp
			}
			if htm == "" {
				htm = ph
			}
		}
	case mt == "text/plain" || mt == "text/html":
		switch strings.ToLower(strings.TrimSpace(enc)) {
		case "base64":
			r = base64.NewDecoder(base64.StdEncoding, r) // skips MIME line breaks
		case "quoted-printable":
			r = quotedprintable.NewReader(r)
		}
		b, _ := io.ReadAll(io.LimitReader(r, 1<<20))
		if mt == "text/html" {
			return "", string(b)
		}
		return strings.TrimSpace(string(b)), ""
	}
	return "", ""
}

func stripHTML(s string) string {
	s = htmlDrop.ReplaceAllString(s, " ")
	s = htmlTag.ReplaceAllString(s, " ")
	return strings.Join(strings.Fields(html.UnescapeString(s)), " ")
}
