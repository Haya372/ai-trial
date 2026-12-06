//nolint:testpackage // escapeLikePattern is unexported
package repository

import "testing"

func TestEscapeLikePattern(t *testing.T) {
	cases := map[string]struct {
		keyword string
		want    string
	}{
		"plain":             {keyword: "meeting", want: `%meeting%`},
		"percent":           {keyword: "100%", want: `%100\%%`},
		"underscore":        {keyword: "a_b", want: `%a\_b%`},
		"backslash":         {keyword: `C:\tmp`, want: `%C:\\tmp%`},
		"escaped sequences": {keyword: `\%_`, want: `%\\\%\_%`},
		"inner space":       {keyword: "team sync", want: `%team sync%`},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			if got := escapeLikePattern(tc.keyword); got != tc.want {
				t.Errorf("escapeLikePattern(%q) = %q, want %q", tc.keyword, got, tc.want)
			}
		})
	}
}
