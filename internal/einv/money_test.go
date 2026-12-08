package einv

import "testing"

func TestParsePaise(t *testing.T) {
	cases := map[string]Paise{"": 0, "0": 0, "50000": 5000000, "1,23,456.7": 12345670, "₹ 500": 50000,
		"Rs.12.05": 1205, ".5": 50, "99999.99": 9999999}
	for in, want := range cases {
		got, err := ParsePaise(in)
		if err != nil || got != want {
			t.Errorf("ParsePaise(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
	for _, bad := range []string{"-5", "1.234", "abc", "12.", "1e5"} {
		if _, err := ParsePaise(bad); err == nil {
			t.Errorf("ParsePaise(%q) should fail", bad)
		}
	}
}

func TestRupees(t *testing.T) {
	for p, want := range map[Paise]string{0: "0.00", 5: "0.05", 12345: "123.45", -250: "-2.50"} {
		if got := p.Rupees(); got != want {
			t.Errorf("%d.Rupees() = %q, want %q", p, got, want)
		}
	}
}

func TestParseRateAndString(t *testing.T) {
	cases := map[string]Rate{"18": 18000, "18%": 18000, "0.25": 250, "1.5": 1500, "0.125": 125, "": 0, "40": 40000}
	for in, want := range cases {
		got, err := ParseRate(in)
		if err != nil || got != want {
			t.Errorf("ParseRate(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
	for _, bad := range []string{"101", "-1", "0.1234", "x"} {
		if _, err := ParseRate(bad); err == nil {
			t.Errorf("ParseRate(%q) should fail", bad)
		}
	}
	for r, want := range map[Rate]string{18000: "18", 9000: "9", 125: "0.125", 1500: "1.5", 0: "0"} {
		if got := r.String(); got != want {
			t.Errorf("Rate(%d).String() = %q, want %q", r, got, want)
		}
	}
}

func TestTaxOnRoundsHalfUp(t *testing.T) {
	// 18% of ₹100.03 is ₹18.0054 → ₹18.01; 9% of ₹0.05 is 0.45 paise → 0.
	if got := TaxOn(10003, 18000); got != 1801 {
		t.Errorf("got %d", got)
	}
	if got := TaxOn(5, 9000); got != 0 {
		t.Errorf("got %d", got)
	}
	// 2.5% of ₹0.30 is 0.75 paise → 1 paisa.
	if got := TaxOn(30, 2500); got != 1 {
		t.Errorf("got %d", got)
	}
	if TaxOn(-100, 18000) != 0 || TaxOn(100, 0) != 0 {
		t.Error("no tax on nothing")
	}
}

func TestWords(t *testing.T) {
	cases := map[Paise]string{
		0:             "Rupees Zero Only",
		100:           "Rupees One Only",
		1150:          "Rupees Eleven and Fifty Paise Only",
		10500050:      "Rupees One Lakh Five Thousand and Fifty Paise Only",
		12345678901:   "Rupees Twelve Crore Thirty Four Lakh Fifty Six Thousand Seven Hundred Eighty Nine and One Paise Only",
		1000000000000: "Rupees One Thousand Crore Only",
		52500:         "Rupees Five Hundred Twenty Five Only",
	}
	for p, want := range cases {
		if got := p.Words(); got != want {
			t.Errorf("%d: got %q want %q", p, got, want)
		}
	}
}

func TestGSTIN(t *testing.T) {
	// 27AAPFU0939F1ZV is the specimen GSTIN widely used in GST documentation.
	if !GSTINChecksumOK("27AAPFU0939F1ZV") {
		t.Fatal("specimen GSTIN should pass")
	}
	if GSTINChecksumOK("27AAPFU0939F1ZW") {
		t.Fatal("altered check character should fail")
	}
	if st, err := CheckGSTIN(" 29abcde1234f1zw "); err != nil || st != 29 {
		t.Fatalf("got %d, %v", st, err)
	}
	for _, bad := range []string{"29ABCDE1234F1Z", "00ABCDE1234F1ZW", "29ABCDE1234F1ZX", "X9ABCDE1234F1ZW", "URP"} {
		if _, err := CheckGSTIN(bad); err == nil {
			t.Errorf("CheckGSTIN(%q) should fail", bad)
		}
	}
	if !ValidPIN("560001") || ValidPIN("060001") || ValidPIN("56001") {
		t.Error("PIN shape")
	}
}
