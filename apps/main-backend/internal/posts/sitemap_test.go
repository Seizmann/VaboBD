package posts

import "testing"

func TestClampSitemapLimitOffset(t *testing.T) {
	if got := clampSitemapLimit(""); got != sitemapDefaultLimit {
		t.Errorf("empty limit = %d", got)
	}
	if got := clampSitemapLimit("99999"); got != sitemapMaxLimit {
		t.Errorf("huge limit = %d", got)
	}
	if got := clampSitemapLimit("25"); got != 25 {
		t.Errorf("limit 25 = %d", got)
	}
	if got := clampSitemapOffset("-5"); got != 0 {
		t.Errorf("negative offset = %d", got)
	}
	if got := clampSitemapOffset("40"); got != 40 {
		t.Errorf("offset 40 = %d", got)
	}
	for _, kind := range []string{"posts", "authors", "tags", "categories"} {
		if _, ok := sitemapQueries[kind]; !ok {
			t.Errorf("missing sitemap kind %q", kind)
		}
	}
}
