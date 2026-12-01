package mailgopher

import (
	"strings"
	"testing"
)

func TestEmailRendersBothParts(t *testing.T) {
	e := Email{
		Subject: "s",
		Title:   "Alarm Triggered",
		Fields:  [][2]string{{"Rule", "<script>alert(1)</script>"}},
		Action:  "Open",
		URL:     "https://wiredeck.example.com/x?token=a&b=c",
		Color:   "#e11d48",
	}

	text := e.Text()
	for _, want := range []string{"Alarm Triggered\n", "Rule: <script>alert(1)</script>\n", "Open:\nhttps://wiredeck.example.com/x?token=a&b=c\n"} {
		if !strings.Contains(text, want) {
			t.Errorf("text is missing %q:\n%s", want, text)
		}
	}

	html := e.HTML()
	for _, want := range []string{
		"&lt;script&gt;alert(1)&lt;/script&gt;",
		`href="https://wiredeck.example.com/x?token=a&amp;b=c"`,
		"background:#e11d48",
	} {
		if !strings.Contains(html, want) {
			t.Errorf("html is missing %q", want)
		}
	}
	// ZgotmplZ is what html/template substitutes for a value it refused.
	for _, bad := range []string{"<script>", "ZgotmplZ"} {
		if strings.Contains(html, bad) {
			t.Errorf("html must not contain %q", bad)
		}
	}

	if bare := (Email{Title: "t"}).HTML(); strings.Contains(bare, "<a ") || !strings.Contains(bare, "#0284c7") {
		t.Errorf("empty sections must be omitted and the default colour applied:\n%s", bare)
	}
}
