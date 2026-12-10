// Command smoke is the live smoke test: it sends one email with an is_test_ key and reads it back, with this SDK.
//
//	export ISENT_API_KEY=is_test_... ISENT_SMOKE_FROM="Smoke <smoke@your-verified-domain>"
//	go run ./examples/smoke
//
// It sends one email, replays the send with the same Idempotency-Key, then reads the email back. It exits non-zero
// on any failure and skips (exit 0) when ISENT_API_KEY is not set. Only is_test_ keys are accepted. ISENT_BASE_URL
// points it at another API; with ISENT_SMOKE_MOCK=1 (a mock such as Prism, which answers with example data) it
// checks only that every call succeeds.
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"
	"time"

	isent "isent.dev/go"
)

func main() {
	defer func() {
		if recover() != nil {
			fail("smoke API call failed.")
		}
	}()

	key := os.Getenv("ISENT_API_KEY")
	if key == "" {
		fmt.Println("smoke: ISENT_API_KEY is not set; skipping the live smoke test.")
		return
	}
	if !strings.HasPrefix(key, "is_test_") {
		fail("ISENT_API_KEY must be an is_test_ key; the smoke test never uses live keys.")
	}
	from := os.Getenv("ISENT_SMOKE_FROM")
	if from == "" {
		fail("ISENT_SMOKE_FROM is not set: a sender on a verified domain, e.g. Smoke <smoke@mail.example.com>.")
	}
	to := os.Getenv("ISENT_SMOKE_TO")
	if to == "" {
		to = from
	}
	mock := os.Getenv("ISENT_SMOKE_MOCK") == "1"

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	client := isent.NewClient(isent.WithAPIKey(key))
	stamp := time.Now().UTC().Format(time.RFC3339Nano)
	subject := "isent SDK smoke " + stamp
	params := isent.SendEmailParams{
		From:    from,
		To:      []string{to},
		Subject: isent.String(subject),
		Text:    isent.String("Sent by the isent Go SDK smoke test at " + stamp + "."),
		Tags:    []isent.EmailTag{{Name: "source", Value: "sdk-smoke"}},
	}
	idempotencyKey := isent.WithIdempotencyKey("smoke-go-" + stamp)

	sent, err := client.Emails.Send(ctx, params, idempotencyKey)
	check("emails.send", err)
	if sent.ID == "" {
		fail("emails.send returned no id.")
	}
	fmt.Println("smoke: sent email")

	var resp isent.Response
	replay, err := client.Emails.Send(ctx, params, idempotencyKey, isent.WithResponse(&resp))
	check("the replay", err)
	if !mock {
		if replay.ID != sent.ID {
			fail("the replay returned a different email id.")
		}
		if !resp.IdempotentReplayed() {
			fail("the replay did not answer idempotent-replayed: true.")
		}
	}
	fmt.Println("smoke: replay returned the same email")

	var email *isent.EmailDetail
	for range 10 {
		email, err = client.Emails.Get(ctx, sent.ID)
		var apiErr *isent.Error
		if err == nil || !errors.As(err, &apiErr) || apiErr.Name != isent.ErrorNameNotFound {
			break
		}
		time.Sleep(time.Second)
	}
	check("emails.get", err)
	if !mock {
		if email.ID != sent.ID {
			fail("emails.get returned a different email id.")
		}
		if email.Subject != subject {
			fail("emails.get returned a different subject.")
		}
		if !hasExpectedRecipient(email.To, to) {
			fail("emails.get did not include the expected recipient.")
		}
	}
	fmt.Println("smoke: read back email")
	fmt.Println("smoke: ok")
}

func hasExpectedRecipient(recipients []string, to string) bool {
	expectedMailbox := extractMailbox(to)
	if expectedMailbox == "" || len(recipients) == 0 {
		return false
	}
	matched := false
	for _, address := range recipients {
		parsed := extractMailbox(address)
		if parsed == "" {
			return false
		}
		if parsed == expectedMailbox {
			matched = true
		}
	}
	return matched
}

const (
	smokeAtom        = `[A-Za-z0-9!#$%&'*+/=?^_` + "`" + `{|}~-]+`
	smokeQuoted      = `"(?:\\.|[^"\\])*"`
	smokeLocalWord   = `(?:` + smokeQuoted + `|` + smokeAtom + `)`
	smokeLocalPart   = smokeLocalWord + `(?:[ \t]*\.[ \t]*` + smokeLocalWord + `)*`
	smokeDomainLabel = `[A-Za-z0-9](?:[A-Za-z0-9-]*[A-Za-z0-9])?`
	smokeDomainName  = smokeDomainLabel + `(?:[ \t]*\.[ \t]*` + smokeDomainLabel + `)*`
	smokeLiteral     = `\[(?:\\.|[^\[\]\\])+\]`
)

var (
	smokeObsPhrase = `[ \t]*(?:` + smokeLocalWord + `(?:` + smokeLocalWord + `|\.|[ \t])*)?`
	smokeAngle     = regexp.MustCompile(
		`\A` + smokeObsPhrase + `<((?:` + smokeQuoted + `|` + smokeLiteral + `|[^";<>])+)>\z`,
	)
	smokeBare        = regexp.MustCompile(`\A(?:` + smokeQuoted + `|` + smokeLiteral + `|[^",;<>])+\z`)
	smokeDomainOnly  = regexp.MustCompile(`\A` + smokeDomainName + `\z`)
	smokeLocalWordRe = regexp.MustCompile(smokeLocalWord)
	smokeAddrSpec    = regexp.MustCompile(
		`\A[ \t]*(` + smokeLocalPart + `)[ \t]*@[ \t]*(` + smokeDomainName + `|` + smokeLiteral + `)[ \t]*\z`,
	)
)

func unescapeQuotedContent(inner string) string {
	var b strings.Builder
	for i := 0; i < len(inner); i++ {
		if inner[i] == '\\' && i+1 < len(inner) {
			i++
			b.WriteByte(inner[i])
			continue
		}
		b.WriteByte(inner[i])
	}
	return b.String()
}

func normalizeDomainLiteral(rawDomain string) (string, bool) {
	var b strings.Builder
	end := len(rawDomain) - 1
	for i := 1; i < end; i++ {
		ch := rawDomain[i]
		switch {
		case ch == '[' || ch == ']':
			return "", false
		case ch == '\\':
			if i+1 >= end {
				return "", false
			}
			i++
			esc := rawDomain[i]
			if esc != '\t' && (esc < 0x20 || esc > 0x7e) {
				return "", false
			}
			if esc == ' ' || esc == '\t' || esc == '[' || esc == ']' || esc == '\\' {
				b.WriteByte('\\')
			}
			b.WriteByte(esc)
		case ch != ' ' && ch != '\t':
			if ch < 0x21 || ch > 0x7e {
				return "", false
			}
			b.WriteByte(ch)
		}
	}
	if b.Len() == 0 {
		return "", false
	}
	return "[" + b.String() + "]", true
}

func stripMailboxComments(raw string) (string, bool) {
	depth := 0
	inQuotes := false
	inLiteral := false
	var b strings.Builder
	for i := 0; i < len(raw); i++ {
		ch := raw[i]
		switch {
		case depth > 0:
			switch ch {
			case '\\':
				if i+1 >= len(raw) {
					return "", false
				}
				i++
			case '(':
				depth++
			case ')':
				depth--
				if depth == 0 {
					b.WriteByte(' ')
				}
			}
		case inQuotes:
			b.WriteByte(ch)
			switch ch {
			case '\\':
				if i+1 >= len(raw) {
					return "", false
				}
				i++
				b.WriteByte(raw[i])
			case '"':
				inQuotes = false
			}
		case inLiteral:
			switch ch {
			case '[':
				return "", false
			case '\\':
				if i+1 >= len(raw) {
					return "", false
				}
				b.WriteByte(ch)
				i++
				b.WriteByte(raw[i])
			case ']':
				inLiteral = false
				b.WriteByte(ch)
			default:
				b.WriteByte(ch)
			}
		case ch == '(':
			depth = 1
		case ch == ')' || ch == ']':
			return "", false
		default:
			switch ch {
			case '"':
				inQuotes = true
			case '[':
				inLiteral = true
			}
			b.WriteByte(ch)
		}
	}
	if depth != 0 || inQuotes || inLiteral {
		return "", false
	}
	return strings.Trim(b.String(), " \t"), true
}

func unfoldMailboxFws(raw string) (string, bool) {
	if raw == "" {
		return "", false
	}
	var b strings.Builder
	escaped := false
	for i := 0; i < len(raw); i++ {
		ch := raw[i]
		switch {
		case ch == '\r':
			if escaped || i+2 >= len(raw) || raw[i+1] != '\n' || (raw[i+2] != ' ' && raw[i+2] != '\t') {
				return "", false
			}
			i++
			continue
		case ch == '\n' || (ch < 0x20 && ch != '\t') || ch >= 0x7f:
			return "", false
		}
		b.WriteByte(ch)
		escaped = !escaped && ch == '\\'
	}
	return b.String(), true
}

func stripWsp(value string) string {
	var b strings.Builder
	for i := 0; i < len(value); i++ {
		if value[i] != ' ' && value[i] != '\t' {
			b.WriteByte(value[i])
		}
	}
	return b.String()
}

func stripObsRoute(angleInner string) string {
	i := 0
	for i < len(angleInner) && (angleInner[i] == ' ' || angleInner[i] == '\t' || angleInner[i] == ',') {
		i++
	}
	if i >= len(angleInner) || angleInner[i] != '@' {
		return angleInner
	}
	inQuotes := false
	inLit := false
	colonIdx := -1
	for j := i; j < len(angleInner); j++ {
		ch := angleInner[j]
		switch {
		case inQuotes:
			switch ch {
			case '\\':
				j++
			case '"':
				inQuotes = false
			}
		case inLit:
			switch ch {
			case '\\':
				j++
			case ']':
				inLit = false
			}
		case ch == '"':
			inQuotes = true
		case ch == '[':
			inLit = true
		case ch == ':':
			colonIdx = j
		}
		if colonIdx >= 0 {
			break
		}
	}
	if colonIdx < 0 {
		return ""
	}
	routeBody := angleInner[:colonIdx]
	var hops []string
	start := 0
	inLit = false
	for k := 0; k < len(routeBody); k++ {
		ch := routeBody[k]
		switch {
		case inLit:
			switch ch {
			case '\\':
				k++
			case ']':
				inLit = false
			}
		case ch == '[':
			inLit = true
		case ch == ',':
			hops = append(hops, routeBody[start:k])
			start = k + 1
		}
	}
	if inLit {
		return ""
	}
	hops = append(hops, routeBody[start:])
	sawHop := false
	for _, rawHop := range hops {
		hop := strings.Trim(rawHop, " \t")
		if hop == "" {
			continue
		}
		if !strings.HasPrefix(hop, "@") {
			return ""
		}
		dom := strings.Trim(hop[1:], " \t")
		if strings.HasPrefix(dom, "[") && strings.HasSuffix(dom, "]") {
			if _, ok := normalizeDomainLiteral(dom); !ok {
				return ""
			}
		} else if !smokeDomainOnly.MatchString(dom) {
			return ""
		}
		sawHop = true
	}
	if !sawHop {
		return ""
	}
	return angleInner[colonIdx+1:]
}

func extractMailbox(raw string) string {
	unfolded, ok := unfoldMailboxFws(raw)
	if !ok {
		return ""
	}
	cleaned, ok := stripMailboxComments(unfolded)
	if !ok || cleaned == "" {
		return ""
	}
	var addrSpec string
	switch angle := smokeAngle.FindStringSubmatch(cleaned); {
	case angle != nil:
		addrSpec = stripObsRoute(angle[1])
	case smokeBare.MatchString(cleaned):
		addrSpec = cleaned
	default:
		return ""
	}
	parts := smokeAddrSpec.FindStringSubmatch(addrSpec)
	if parts == nil {
		return ""
	}
	rawLocal, rawDomain := parts[1], parts[2]
	words := smokeLocalWordRe.FindAllString(rawLocal, -1)
	for i, w := range words {
		if strings.HasPrefix(w, "\"") {
			words[i] = unescapeQuotedContent(w[1 : len(w)-1])
		}
	}
	localVal := strings.Join(words, ".")
	domainVal := stripWsp(rawDomain)
	if strings.HasPrefix(rawDomain, "[") {
		lit, ok := normalizeDomainLiteral(rawDomain)
		if !ok {
			return ""
		}
		domainVal = lit
	}
	return strings.ToLower(localVal) + "@" + strings.ToLower(domainVal)
}

func check(what string, err error) {
	if err == nil {
		return
	}
	fail(what + " failed.")
}

func fail(message string) {
	fmt.Fprintln(os.Stderr, "smoke: FAIL "+message)
	os.Exit(1)
}
