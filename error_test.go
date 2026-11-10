// Test situations that are expected to fail.

package netpbm

import (
	"errors"
	"fmt"
	"image"
	"strings"
	"testing"
)

func TestPPMHeaderIntOverflow(t *testing.T) {
	header := strings.NewReader(`P6
# These sizes exceed 2^63-1.
9223372036854775810 18446744073709551600
255
`)
	cfg, _, err := image.DecodeConfig(header)
	if err == nil {
		t.Fatalf("Expected an integer overflow but received %#v", cfg)
	}
}

func TestPGMHeaderNegativesAndZeros(t *testing.T) {
	// Test all combinations of positive, negative, and zero for the header
	// fields.
	for _, wd := range []int{10, 0, -10} {
		for _, ht := range []int{1, 0, -1} {
			for _, mv := range []int{75, 0, -75} {
				if wd > 0 && ht > 0 && mv > 0 {
					continue
				}
				header := strings.NewReader(fmt.Sprintf(`P5
%d %d
%d
`,
					wd, ht, mv))
				cfg, _, err := image.DecodeConfig(header)
				if err == nil {
					t.Fatalf("Expected to reject header {wd=%d, ht=%d, mv=%d} but received %#v",
						wd, ht, mv, cfg)
				}
			}
		}
	}
}

func TestPAMHeaderNegativesAndZeros(t *testing.T) {
	// Test all combinations of positive, negative, and zero for the header
	// fields.
	for _, wd := range []int{10, 0, -10} {
		for _, ht := range []int{1, 0, -1} {
			for _, dp := range []int{3, 0, -3} {
				for _, mv := range []int{75, 0, -75} {
					if wd > 0 && ht > 0 && dp > 0 && mv > 0 {
						continue
					}
					header := strings.NewReader(fmt.Sprintf(`P7
WIDTH %d
HEIGHT %d
DEPTH %d
MAXVAL %d
TUPLTYPE RGB
ENDHDR
`,
						wd, ht, dp, mv))
					cfg, _, err := image.DecodeConfig(header)
					if err == nil {
						t.Fatalf("Expected to reject header {wd=%d, ht=%d, dp=%d, mv=%d} but received %#v",
							wd, ht, dp, mv, cfg)
					}
				}
			}
		}
	}
}

func TestPPMHeaderProductOverflow(t *testing.T) {
	tmpl := `P6
%d %d
%d
`
	// Test a case that just barely overflows (1239850263*1239850262*3*2 =
	// 9223372040527913436 > 9223372036854775807).
	wd, ht, mv := 1239850263, 1239850262, 65535
	header := strings.NewReader(fmt.Sprintf(tmpl, wd, ht, mv))
	_, _, err := image.DecodeConfig(header)
	if err == nil {
		t.Fatalf("PPM header {wd=%d, ht=%d, mv=%d} should have overflowed int but didn't", wd, ht, mv)
	}

	// Test a case that just barely doesn't overflow
	// (1239850262*1239850262*3*2 = 9223372033088811864 <=
	// 9223372036854775807).
	wd--
	header = strings.NewReader(fmt.Sprintf(tmpl, wd, ht, mv))
	_, _, err = image.DecodeConfig(header)
	if err != nil {
		t.Fatal(err)
	}
}

func TestPAMHeaderProductOverflow(t *testing.T) {
	tmpl := `P7
WIDTH %d
HEIGHT %d
DEPTH %d
MAXVAL %d
TUPLTYPE RGB_ALPHA
ENDHDR
`

	// Test a case that just barely overflows (1073741824*1073741824*4*2 =
	// 9223372036854775808 > 9223372036854775807).
	wd, ht, dp, mv := 1073741824, 1073741824, 4, 65535
	header := strings.NewReader(fmt.Sprintf(tmpl, wd, ht, dp, mv))
	_, _, err := image.DecodeConfig(header)
	if err == nil {
		t.Fatalf("PAM header {wd=%d, ht=%d, dp=%d, mv=%d} should have overflowed int but didn't", wd, ht, dp, mv)
	}

	// Test a case that just barely doesn't overflow
	// (1239850261*1239850262*3*2 = 9223372028264841216 <=
	// 9223372036854775807).
	wd--
	header = strings.NewReader(fmt.Sprintf(tmpl, wd, ht, dp, mv))
	_, _, err = image.DecodeConfig(header)
	if err != nil {
		t.Fatal(err)
	}
}

func TestTruncatedPPM(t *testing.T) {
	pl2str := map[bool]string{false: "raw", true: "plain"}
	for _, plain := range []bool{false, true} {
		for trunc := 1; trunc < 100; trunc += 10 {
			r := generateMonochromePPM(100, 100, plain, -trunc)
			_, _, err := image.Decode(r)
			if err == nil {
				t.Fatalf("Expected a %s PPM truncated by %d value(s) to fail, but it didn't",
					pl2str[plain], trunc)
			}
		}
	}
}

func TestPBMExcessiveSize(t *testing.T) {
	// Ensure that a 100x100 PBM triggers an excessive-size error
	// if limited to 100*100-1 data bytes.
	opts := DecodeOptions{DataLimit: 100*100 - 1}
	for _, magic := range []string{"P1", "P4"} {
		r := strings.NewReader(magic + "\n100 100\n")
		_, err := Decode(r, &opts)
		if err == nil {
			t.Fatal("Expected an \"image too large\" error but received no error")
		}
		if !errors.Is(err, ErrRejected) {
			t.Fatal(err)
		}
	}

	// Ensure that a 100x100 PBM triggers an excessive-size error if
	// limited to 100*100 data bytes when the target format is PGM, but the
	// maximum channel value is 500 (2 bytes per input value).
	opts = DecodeOptions{DataLimit: 100 * 100, Target: PGM, PBMMaxValue: 500}
	for _, magic := range []string{"P1", "P4"} {
		r := strings.NewReader(magic + "\n100 100\n")
		_, err := Decode(r, &opts)
		if err == nil {
			t.Fatal("Expected an \"image too large\" error but received no error")
		}
		if !errors.Is(err, ErrRejected) {
			t.Fatal(err)
		}
	}

	// Ensure that a 100x100 PBM triggers an excessive-size error if
	// limited to 100*100 data bytes when the target format is PPM (3 bytes
	// per input value).
	opts = DecodeOptions{DataLimit: 100 * 100, Target: PPM}
	for _, magic := range []string{"P1", "P4"} {
		r := strings.NewReader(magic + "\n100 100\n")
		_, err := Decode(r, &opts)
		if err == nil {
			t.Fatal("Expected an \"image too large\" error but received no error")
		}
		if !errors.Is(err, ErrRejected) {
			t.Fatal(err)
		}
	}
}

func TestPGMExcessiveSize(t *testing.T) {
	// Ensure that a 100x100 PGM triggers an excessive-size error
	// if limited to 100*100-1 data bytes.
	opts := DecodeOptions{DataLimit: 100*100 - 1}
	for _, magic := range []string{"P2", "P5"} {
		r := strings.NewReader(magic + "\n100 100\n255\n")
		_, err := Decode(r, &opts)
		if err == nil {
			t.Fatal("Expected an \"image too large\" error but received no error")
		}
		if !errors.Is(err, ErrRejected) {
			t.Fatal(err)
		}
	}

	// Ensure that a 100x100 PGM triggers an excessive-size error if
	// limited to 100*100 data bytes but with a maximum channel value of
	// 500 (2 bytes per input value).
	opts = DecodeOptions{DataLimit: 100 * 100}
	for _, magic := range []string{"P2", "P5"} {
		r := strings.NewReader(magic + "\n100 100\n500\n")
		_, err := Decode(r, &opts)
		if err == nil {
			t.Fatal("Expected an \"image too large\" error but received no error")
		}
		if !errors.Is(err, ErrRejected) {
			t.Fatal(err)
		}
	}

	// Ensure that a 100x100 PGM triggers an excessive-size error if
	// limited to 100*100 data bytes when the target format is PPM (3 bytes
	// per input value).
	opts = DecodeOptions{DataLimit: 100 * 100, Target: PPM}
	for _, magic := range []string{"P2", "P5"} {
		r := strings.NewReader(magic + "\n100 100\n255\n")
		_, err := Decode(r, &opts)
		if err == nil {
			t.Fatal("Expected an \"image too large\" error but received no error")
		}
		if !errors.Is(err, ErrRejected) {
			t.Fatal(err)
		}
	}
}

func TestPPMExcessiveSize(t *testing.T) {
	// Ensure that a 100x100 PPM triggers an excessive-size error
	// if limited to 100*100*3-1 data bytes.
	opts := DecodeOptions{DataLimit: 100*100*3 - 1}
	for _, magic := range []string{"P3", "P6"} {
		r := strings.NewReader(magic + "\n100 100\n255\n")
		_, err := Decode(r, &opts)
		if err == nil {
			t.Fatal("Expected an \"image too large\" error but received no error")
		}
		if !errors.Is(err, ErrRejected) {
			t.Fatal(err)
		}
	}

	// Ensure that a 100x100 PPM triggers an excessive-size error if
	// limited to 100*100*3 data bytes but with a maximum channel value of
	// 500 (2 bytes per input value).
	opts = DecodeOptions{DataLimit: 100 * 100 * 3}
	for _, magic := range []string{"P3", "P6"} {
		r := strings.NewReader(magic + "\n100 100\n500\n")
		_, err := Decode(r, &opts)
		if err == nil {
			t.Fatal("Expected an \"image too large\" error but received no error")
		}
		if !errors.Is(err, ErrRejected) {
			t.Fatal(err)
		}
	}
}

func TestPAMExcessiveSize(t *testing.T) {
	// Ensure that a 100x100 PPM triggers an excessive-size error
	// if limited to 100*100*4-1 data bytes.
	opts := DecodeOptions{DataLimit: 100*100*4 - 1}
	r := strings.NewReader(`P7
WIDTH 512
HEIGHT 512
DEPTH 4
MAXVAL 255
TUPLTYPE RGB_ALPHA
ENDHDR
`)
	_, err := Decode(r, &opts)
	if err == nil {
		t.Fatal("Expected an \"image too large\" error but received no error")
	}
	if !errors.Is(err, ErrRejected) {
		t.Fatal(err)
	}

	// Ensure that a 100x100 PPM triggers an excessive-size error if
	// limited to 100*100*4 data bytes but with a maximum channel value of
	// 500 (2 bytes per input value).
	opts = DecodeOptions{DataLimit: 100 * 100 * 4}
	r = strings.NewReader(`P7
WIDTH 512
HEIGHT 512
DEPTH 4
MAXVAL 500
TUPLTYPE RGB_ALPHA
ENDHDR
`)
	_, err = Decode(r, &opts)
	if err == nil {
		t.Fatal("Expected an \"image too large\" error but received no error")
	}
	if !errors.Is(err, ErrRejected) {
		t.Fatal(err)
	}
}
