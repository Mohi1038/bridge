package dev.bridge.app.sync

object OtpExtractor {
    private val cueRegex = Regex(
        """(?i)\b(otp|one[- ]time|verification code|verify(?:ing)?|2fa|passcode|security code|login code|sign[- ]?in code|auth(?:entication)? code|confirm(?:ation)? code|access code|pin code|reset code)\b""",
    )
    private val googleRegex = Regex("""\bG-(\d{6})\b""")
    private val labeledTokenRegex = Regex(
        """(?i)(?:otp|code|passcode|pin)\s*(?:is|:|=|-|#)?\s*(\d{3}[-\s]\d{3}|\d{4,8})\b""",
    )
    private val leadingTokenRegex = Regex(
        """(?i)\b(\d{3}[-\s]\d{3}|\d{4,8})\s+(?:is your|is the)\s+(?:otp|one[- ]time|verification|security|login|sign[- ]?in|auth|confirmation|access|2fa)\b""",
    )
    private val genericTokenRegex = Regex("""(?:^|[^0-9$€₹£+])(\d{4,8})(?:$|[^0-9])""")
    private val yearRegex = Regex("""^(?:19|20)\d{2}$""")

    fun extract(title: String, body: String): String? {
        val combined = "$title\n$body".trim()
        if (combined.isEmpty()) return null

        googleRegex.find(combined)?.let { return it.groupValues[1] }
        if (!cueRegex.containsMatchIn(combined)) return null

        leadingTokenRegex.find(combined)?.let { return digitsOnly(it.groupValues[1]) }
        labeledTokenRegex.find(combined)?.let {
            val code = digitsOnly(it.groupValues[1])
            if (code.length in 4..8) return code
        }

        for (match in genericTokenRegex.findAll(combined)) {
            val group = match.groups[1] ?: continue
            val tok = group.value
            if (yearRegex.matches(tok)) continue
            val start = group.range.first
            val end = group.range.last + 1
            if (start > 0 && (combined[start - 1] == '$' || combined[start - 1] == '+')) continue
            if (end < combined.length && combined[end] == '-') continue
            return tok
        }
        return null
    }

    private fun digitsOnly(s: String): String = buildString {
        for (ch in s) {
            if (ch in '0'..'9') append(ch)
        }
    }
}
