package ptb

// Guard: dokumentasi tidak boleh memuat tarif/paket lama (lihat /docs/pricing).

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

const pricingURL = "https://developers.papertobillion.com/docs/pricing"

const (
	nd     = `(?:^|[^\d.,])`
	free   = `(?:gratis|free|` + nd + `0\s*kredit|` + nd + `0\s*credits?|免費|免费|無料|무료|` + nd + `0\s*(?:クレジット|크레딧|點|点))`
	docSep = `[^\n;.。、，,]`
)

var stalePricing = []struct {
	name string
	re   *regexp.Regexp
}{
	{"304 gratis", regexp.MustCompile(`(?i)\b304\b` + docSep + `{0,60}` + free)},
	{"304 gratis", regexp.MustCompile(`(?i)` + free + docSep + `{0,40}\b304\b`)},
	{"304 tidak ditagih", regexp.MustCompile(`(?i)\b304\b[^\n]{0,30}(?:tidak dipotong|tidak ditagih|not charged|not billed)`)},
	{"paket lama Dev/Pro", regexp.MustCompile(`(?i)\b(?:Dev|Pro)\s+\d|(?:^|[^\pL])(?:paket|plan|プラン|플랜|方案|計劃|计划)\s+(?:Dev|Pro)\b|\b(?:Dev|Pro)\s+(?:plan|paket|プラン|플랜|方案)`)},
	{"Rp180", regexp.MustCompile(`Rp\s?180\b`)},
	{"Rp600.000 lama", regexp.MustCompile(`Rp\s?600\.000`)},
	{"1.800.000", regexp.MustCompile(`1\.800\.000`)},
	{"1 kredit per 1.000 trade", regexp.MustCompile(`(?i)\b1\s+(?:kredit|credits?)\s+per\s+1[.,]000\s+trade`)},
	{"EOD 1 kredit", regexp.MustCompile(`(?i)\bEOD\b[^\n\d]{0,40}` + nd + `1\s*(?:kredit|credits?|クレジット|크레딧|點|点)`)},
}

func scanStalePricing(text string) []string {
	var hits []string
	for i, line := range strings.Split(text, "\n") {
		for _, p := range stalePricing {
			loc := p.re.FindStringIndex(line)
			if loc == nil {
				continue
			}
			// Rp600.000 sah untuk Business 150.000 kredit.
			if p.name == "Rp600.000 lama" && strings.HasSuffix(line[:loc[0]], "150.000 · ") {
				continue
			}
			m := line[loc[0]:loc[1]]
			if len(m) > 80 {
				m = m[:80]
			}
			hits = append(hits, fmt.Sprintf("%d: [%s] %s", i+1, p.name, m))
		}
	}
	return hits
}

func docFiles(t *testing.T) []string {
	t.Helper()
	files, err := filepath.Glob("README*.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{"docs", "examples", "spec"} {
		_ = filepath.WalkDir(d, func(p string, e fs.DirEntry, err error) error {
			if err == nil && !e.IsDir() {
				files = append(files, p)
			}
			return nil
		})
	}
	return files
}

func TestDocsNoStalePricing(t *testing.T) {
	for _, f := range docFiles(t) {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, h := range scanStalePricing(string(b)) {
			t.Errorf("tarif/paket lama: %s:%s", f, h)
		}
	}
}

func TestReadmesLinkPricing(t *testing.T) {
	readmes, _ := filepath.Glob("README*.md")
	if len(readmes) < 6 {
		t.Fatalf("README kurang dari 6: %v", readmes)
	}
	for _, f := range readmes {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(b), pricingURL) {
			t.Errorf("%s tanpa tautan %s", f, pricingURL)
		}
	}
}

func TestScanStalePricingCases(t *testing.T) {
	for _, s := range []string{"Dev 25", "paket Pro", "Pro plan", "Rp180/kredit", "Rp600.000", "1.800.000",
		"respons 304 gratis", "304 responses are free", "304 tidak dipotong", "EOD 1 kredit", "1 kredit per 1.000 trade"} {
		if len(scanStalePricing(s)) == 0 {
			t.Errorf("tidak terdeteksi: %q", s)
		}
	}
	for _, s := range []string{"Production Developer provider", "`/market/eod` 10 kredit per halaman",
		"0 untuk akun gratis dan error; 304 ditagih seperti respons penuh", "150.000 · Rp600.000", "Business 60.000 credits"} {
		if h := scanStalePricing(s); len(h) > 0 {
			t.Errorf("false positive %q: %v", s, h)
		}
	}
}
