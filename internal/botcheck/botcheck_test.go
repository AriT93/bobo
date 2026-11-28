package botcheck

import "testing"

func TestLooks(t *testing.T) {
	for _, tt := range []struct {
		name  string
		title string
		lines []string
		want  bool
	}{
		{"google captcha title", "Sorry...", []string{"Our systems have detected unusual traffic from your computer network."}, true},
		{"title match", "Are you a robot?", nil, true},
		{"case insensitive", "", []string{"VERIFY YOU ARE HUMAN to continue"}, true},
		{"captcha widget", "Login", []string{"Solve the CAPTCHA below"}, true},
		{"reddit challenge", "Reddit - Prove your humanity", nil, true},
		{"reddit challenge body", "", []string{"Prove your humanity to continue"}, true},
		{"cloudflare interstitial", "Just a moment...", nil, true},
		{"phrase after line five", "Guide", []string{"a", "b", "c", "d", "e", "unusual traffic"}, false},
		{"article", "Go 1.22 release", []string{"Go 1.22 adds range over integers."}, false},
		{"empty", "", nil, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := Looks(tt.title, tt.lines); got != tt.want {
				t.Errorf("got %v want %v", got, tt.want)
			}
		})
	}
}
