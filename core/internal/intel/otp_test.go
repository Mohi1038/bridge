package intel

import "testing"

func TestExtractOTP(t *testing.T) {
	cases := []struct {
		name  string
		title string
		body  string
		want  string
	}{
		{"google_prefix", "Google", "G-482910 is your Google verification code.", "482910"},
		{"leading_code", "Messages", "739201 is your one-time passcode for Acme Bank.", "739201"},
		{"labeled_otp", "HDFC Bank", "Your OTP is 551829 for transaction of Rs 1500. Do not share.", "551829"},
		{"hyphenated", "GitHub", "Your 2FA login code: 123-456", "123456"},
		{"four_digit", "WhatsApp", "Your verification code: 4921", "4921"},
		{"eight_digit", "Steam", "Security code 84920173", "84920173"},
		{"generic_fallback_skips_year", "Auth", "Copyright 2026. Your verify token is 918273.", "918273"},
		{"no_cue_price", "Shop", "Payment received $1234 for order 55432", ""},
		{"no_cue_inr", "Bank", "Debited ₹1500 from account ending 4821", ""},
		{"no_cue_phone", "Call", "Missed call from +919876543210", ""},
		{"empty", "", "", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := ExtractOTP(tc.title, tc.body); got != tc.want {
				t.Fatalf("ExtractOTP(%q, %q) = %q, want %q", tc.title, tc.body, got, tc.want)
			}
		})
	}
}
