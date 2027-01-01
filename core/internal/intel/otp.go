package intel

import (
	"regexp"
	"strings"
)

var (
	otpCueRe = regexp.MustCompile(`(?i)\b(otp|one[- ]time|verification code|verify(?:ing)?|2fa|passcode|security code|login code|sign[- ]?in code|auth(?:entication)? code|confirm(?:ation)? code|access code|pin code|reset code)\b`)
	googleRe = regexp.MustCompile(`\bG-(\d{6})\b`)
	// Explicitly labeled code like "code: 123456", "code is 123-456", "OTP 482910"
	labeledTokenRe = regexp.MustCompile(`(?i)(?:otp|code|passcode|pin)\s*(?:is|:|=|-|#)?\s*(\d{3}[-\s]\d{3}|\d{4,8})\b`)
	// Trailing label like "482910 is your verification code"
	leadingTokenRe = regexp.MustCompile(`(?i)\b(\d{3}[-\s]\d{3}|\d{4,8})\s+(?:is your|is the)\s+(?:otp|one[- ]time|verification|security|login|sign[- ]?in|auth|confirmation|access|2fa)\b`)
	// Generic 4-8 digit token when contextual cue is present anywhere in message
	genericTokenRe = regexp.MustCompile(`(?:^|[^0-9$€₹£+])(\d{4,8})(?:$|[^0-9])`)
	yearRe         = regexp.MustCompile(`^(?:19|20)\d{2}$`)
)

// ExtractOTP detects a 4–8 digit 2FA / OTP verification code from a notification title and body.
// It requires a strong OTP cue (or Google's G-123456 format) to avoid false positives on prices,
// years, order IDs, or phone numbers.
func ExtractOTP(title, body string) string {
	combined := strings.TrimSpace(title + "\n" + body)
	if combined == "" {
		return ""
	}
	if m := googleRe.FindStringSubmatch(combined); len(m) == 2 {
		return m[1]
	}
	if !otpCueRe.MatchString(combined) {
		return ""
	}
	if m := leadingTokenRe.FindStringSubmatch(combined); len(m) == 2 {
		return normalizeDigits(m[1])
	}
	if m := labeledTokenRe.FindStringSubmatch(combined); len(m) == 2 {
		code := normalizeDigits(m[1])
		if len(code) >= 4 && len(code) <= 8 {
			return code
		}
	}
	matches := genericTokenRe.FindAllStringSubmatchIndex(combined, -1)
	for _, idx := range matches {
		if len(idx) < 4 {
			continue
		}
		tok := combined[idx[2]:idx[3]]
		// Skip lone 4-digit years (e.g. 2025, 2026) when falling back to generic scan.
		if yearRe.MatchString(tok) {
			continue
		}
		// Skip tokens directly preceded by currency symbols or "+" (phone prefix).
		if idx[2] > 0 {
			prev := combined[idx[2]-1]
			if prev == '$' || prev == '+' {
				continue
			}
		}
		// Skip tokens embedded in longer hyphenated phone numbers.
		if idx[3] < len(combined) && combined[idx[3]] == '-' {
			continue
		}
		return tok
	}
	return ""
}

func normalizeDigits(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] >= '0' && s[i] <= '9' {
			b.WriteByte(s[i])
		}
	}
	return b.String()
}
