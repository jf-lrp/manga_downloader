package sites

import (
	"reflect"
	"testing"
)

func TestMangafireMatches(t *testing.T) {
	for _, u := range []string{
		"https://mangafire.to/title/82043-bouryoku-banzai/volume/287751",
		"https://mangafire.cc/title/x/chapter/1",
	} {
		if got := For(u).Name(); got != "mangafire" {
			t.Errorf("For(%q) = %s, want mangafire", u, got)
		}
	}
}

func TestMissingPages(t *testing.T) {
	tests := []struct {
		numbers []int
		want    []string
	}{
		{[]int{1, 2, 3}, nil},
		{[]int{1, 2, 4, 6}, []string{"3", "5"}},
		{[]int{2, 3}, []string{"1"}},
		{[]int{1, 0, 3}, nil},
	}
	for _, tt := range tests {
		if got := missingPages(tt.numbers); !reflect.DeepEqual(got, tt.want) {
			t.Errorf("missingPages(%v) = %q, want %q", tt.numbers, got, tt.want)
		}
	}
}

func TestMangafireLive(t *testing.T) {
	pageURL := liveURL(t, "MANGA_LIVE_MANGAFIRE")
	urls, captured, _ := loadLive(t, pageURL)
	if len(urls) == 0 {
		t.Fatal("no page images found")
	}
	missing := 0
	for _, u := range urls {
		if _, ok := captured[u]; !ok {
			missing++
		}
	}
	t.Logf("%d pages, %d not captured by the browser", len(urls), missing)
	if missing > 0 {
		t.Errorf("%d of %d pages would need a second download", missing, len(urls))
	}
}
