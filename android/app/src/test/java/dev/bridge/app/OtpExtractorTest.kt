package dev.bridge.app

import dev.bridge.app.sync.OtpExtractor
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

class OtpExtractorTest {
    @Test
    fun extractsReal2faAndOtpCodes() {
        assertEquals("482910", OtpExtractor.extract("Google", "G-482910 is your Google verification code."))
        assertEquals("739201", OtpExtractor.extract("Messages", "739201 is your one-time passcode for Acme Bank."))
        assertEquals("551829", OtpExtractor.extract("HDFC Bank", "Your OTP is 551829 for transaction of Rs 1500."))
        assertEquals("123456", OtpExtractor.extract("GitHub", "Your 2FA login code: 123-456"))
        assertEquals("4921", OtpExtractor.extract("WhatsApp", "Your verification code: 4921"))
        assertEquals("918273", OtpExtractor.extract("Auth", "Copyright 2026. Your verify token is 918273."))
    }

    @Test
    fun rejectsFalsePositives() {
        assertNull(OtpExtractor.extract("Shop", "Payment received \$1234 for order 55432"))
        assertNull(OtpExtractor.extract("Bank", "Debited ₹1500 from account ending 4821"))
        assertNull(OtpExtractor.extract("Call", "Missed call from +919876543210"))
        assertNull(OtpExtractor.extract("", ""))
    }
}
