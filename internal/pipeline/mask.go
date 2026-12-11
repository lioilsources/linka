package pipeline

import (
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"linka/internal/dataset"
	"linka/internal/model"
)

// Mask tags (plan §7.1).
const (
	TagName    = "[JMÉNO]"
	TagPhone   = "[TELEFON]"
	TagCustNo  = "[ZÁK. ČÍSLO]"
	TagBirth   = "[DATUM NAR.]"
	TagAddress = "[ADRESA]"
	TagEmail   = "[E-MAIL]"
)

var piiTag = map[string]string{
	"name": TagName, "phone": TagPhone, "customer_no": TagCustNo,
	"birth_date": TagBirth, "address": TagAddress, "email": TagEmail,
}

var digitWord = `(?:nula|jedna|jeden|jedno|dva|dvě|tři|čtyři|pět|šest|sedm|osm|devět)`

var (
	reEmail       = regexp.MustCompile(`[\p{L}\p{N}._%+-]+@[\p{L}\p{N}.-]+\.[a-zA-Z]{2,}`)
	rePhone       = regexp.MustCompile(`(?:\+\s?420[\s-]?)?\d{3}[\s-]?\d{3}[\s-]?\d{3}`)
	reCustNo      = regexp.MustCompile(`\d(?:[\s-]?\d){7}`)
	reDate        = regexp.MustCompile(`\d{1,2}\.\s?\d{1,2}\.\s?(?:19|20)\d{2}`)
	reWordDate    = regexp.MustCompile(`(?i)\d{1,2}\.\s*(?:ledna|února|března|dubna|května|června|července|srpna|září|října|listopadu|prosince)\s+(?:19|20)\d{2}`)
	reISODate     = regexp.MustCompile(`(?:19|20)\d{2}-\d{2}-\d{2}`)
	reSpelledNums = regexp.MustCompile(`(?i)` + digitWord + `(?:[\s,]+` + digitWord + `){5,}`)
)

// Masker replaces personal data with tags. Known customer data (the CRM card) is used in
// addition to regexes and the PII spans found by the analysis.
type Masker struct {
	literals []literal
}

type literal struct {
	re  *regexp.Regexp
	tag string
}

// NewMasker builds a masker for one call.
func NewMasker(cust *dataset.Customer, pii []model.PII) *Masker {
	m := &Masker{}
	add := func(text, tag string, inflect bool) {
		text = strings.TrimSpace(text)
		if utf8.RuneCountInString(text) < 3 {
			return
		}
		pat := regexp.QuoteMeta(text)
		pat = strings.ReplaceAll(pat, `\ `, `\s+`)
		pat = strings.ReplaceAll(pat, " ", `\s+`)
		if inflect {
			// Czech declension: match the stem plus any letters (Vrba → Vrbovi, Tomáš → Tomášovi).
			r := []rune(text)
			if len(r) >= 4 {
				pat = regexp.QuoteMeta(string(r[:len(r)-1])) + `\p{L}*`
			}
		}
		m.literals = append(m.literals, literal{regexp.MustCompile(pat), tag})
	}
	if cust != nil {
		if cust.Name != "" {
			add(cust.Name, TagName, false)
			for _, part := range strings.Fields(cust.Name) {
				if isCapitalized(part) {
					add(part, TagName, true)
				}
			}
		}
		add(cust.CustomerNo, TagCustNo, false)
		add(cust.Phone, TagPhone, false)
		add(cust.Address, TagAddress, false)
		if street, _, ok := strings.Cut(cust.Address, ","); ok {
			add(street, TagAddress, false)
			// Street name alone, declined ("v Signálové"), when it is a capitalized word.
			if f := strings.Fields(street); len(f) > 0 && isCapitalized(f[0]) && utf8.RuneCountInString(f[0]) >= 5 {
				add(f[0], TagAddress, true)
			}
		}
		if cust.BirthDate != "" {
			add(cust.BirthDate, TagBirth, false)
			if t, err := time.Parse("2006-01-02", cust.BirthDate); err == nil {
				add(t.Format("2. 1. 2006"), TagBirth, false)
				add(t.Format("2.1.2006"), TagBirth, false)
			}
		}
	}
	for _, p := range pii {
		tag, ok := piiTag[p.Type]
		if !ok {
			continue
		}
		add(p.Text, tag, false)
		if p.Type == "name" {
			for _, part := range strings.Fields(p.Text) {
				if isCapitalized(part) {
					add(part, TagName, true)
				}
			}
		}
	}
	// Longer patterns first so a full name wins over its parts.
	sort.SliceStable(m.literals, func(i, j int) bool {
		return len(m.literals[i].re.String()) > len(m.literals[j].re.String())
	})
	return m
}

func isCapitalized(s string) bool {
	r, _ := utf8.DecodeRuneInString(s)
	return unicode.IsUpper(r) && utf8.RuneCountInString(s) >= 3
}

// Text masks one string.
func (m *Masker) Text(s string) string {
	for _, l := range m.literals {
		s = replaceBounded(s, l.re, l.tag)
	}
	s = reEmail.ReplaceAllString(s, TagEmail)
	s = replaceBounded(s, reWordDate, TagBirth)
	s = replaceBounded(s, reISODate, TagBirth)
	s = replaceBounded(s, reDate, TagBirth)
	s = replaceBounded(s, rePhone, TagPhone)
	s = replaceBounded(s, reCustNo, TagCustNo)
	s = replaceBounded(s, reSpelledNums, TagCustNo)
	return s
}

// Segments returns copies with MaskedText set.
func (m *Masker) Segments(segs []model.Segment) []model.Segment {
	out := make([]model.Segment, len(segs))
	for i, g := range segs {
		g.MaskedText = m.Text(g.Text)
		out[i] = g
	}
	return out
}

// Analysis masks the free-text fields that go into the index.
func (m *Masker) Analysis(a *model.Analysis) *model.Analysis {
	c := *a
	c.Summary = m.Text(a.Summary)
	c.IssueSignature = m.Text(a.IssueSignature)
	c.Symptoms = m.list(a.Symptoms)
	c.ResolutionSteps = m.list(a.ResolutionSteps)
	c.CRMNote = m.Text(a.CRMNote)
	c.NextAction = m.Text(a.NextAction)
	if a.RootCause != nil {
		c.RootCause = model.Ptr(m.Text(*a.RootCause))
	}
	if a.FollowupSMS != nil {
		c.FollowupSMS = model.Ptr(m.Text(*a.FollowupSMS))
	}
	return &c
}

func (m *Masker) list(l []string) []string {
	out := make([]string, len(l))
	for i, s := range l {
		out[i] = m.Text(s)
	}
	return out
}

// replaceBounded replaces matches that are not glued to other letters/digits
// (Go's \b is ASCII-only, which breaks on Czech letters).
func replaceBounded(s string, re *regexp.Regexp, tag string) string {
	idx := re.FindAllStringIndex(s, -1)
	if idx == nil {
		return s
	}
	var b strings.Builder
	last := 0
	for _, ix := range idx {
		a, e := ix[0], ix[1]
		if a < last {
			continue
		}
		if a > 0 {
			r, _ := utf8.DecodeLastRuneInString(s[:a])
			if isWordRune(r) {
				continue
			}
		}
		if e < len(s) {
			r, _ := utf8.DecodeRuneInString(s[e:])
			if isWordRune(r) {
				continue
			}
		}
		b.WriteString(s[last:a])
		b.WriteString(tag)
		last = e
	}
	b.WriteString(s[last:])
	return b.String()
}

func isWordRune(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }
