package domain

import "testing"

func TestValidatePasswordNeedsLetterDigitAndSpecial(t *testing.T) {
	for pw, ok := range map[string]bool{
		"Abcdefgh1!": true, "abcdefghij": false, "1234567890!": false, "abcdefghi1": false, "Short1!": false, "pässword12#": true, "          ": false,
	} {
		if err := ValidatePassword(pw); (err == nil) != ok {
			t.Errorf("%q: ok=%v err=%v", pw, ok, err)
		}
	}
}

func TestAddressValidate(t *testing.T) {
	good := Address{Line1: "12 MG Road, Block-A #4", City: "Bengaluru", State: "Karnataka", Pincode: "560001"}
	if err := good.Validate(); err != nil {
		t.Fatal(err)
	}
	for name, a := range map[string]Address{
		"script in line":  {Line1: "<script>alert(1)</script>"},
		"leading zero":    {Pincode: "060001"},
		"letters in pin":  {Pincode: "56O001"},
		"short pin":       {Pincode: "5600"},
		"quote injection": {City: "x\"; DROP TABLE users;--"},
	} {
		if a.Validate() == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}

func TestEmailRejectsDisplayNamesAndInjection(t *testing.T) {
	u := &User{}
	for email, ok := range map[string]bool{
		"asha@example.com": true, "": true, "Asha <asha@example.com>": false, "a@b.c\r\nBcc: x@y.z": false, "a b@example.com": false, "a@example.com,b@example.com": false,
	} {
		if err := u.UpdateProfile("Asha Rao", email); (err == nil) != ok {
			t.Errorf("%q: ok=%v err=%v", email, ok, err)
		}
	}
}

func TestValidateUploadName(t *testing.T) {
	for name, ok := range map[string]bool{
		"logo.png": true, "my.logo.v2.png": true, "vouchers.csv": true, "file.php.jpg": false, "shell.PHP.png": false, "a.jsp.jpg": false,
		"x.php": false, "": false, "a/b.png": false, "evil\x00.png": false, "page.html.png": false,
	} {
		if err := ValidateUploadName(name); (err == nil) != ok {
			t.Errorf("%q: ok=%v err=%v", name, ok, err)
		}
	}
}
