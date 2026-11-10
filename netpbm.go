/*
Package netpbm implements image decoders and encoders for the Netpbm image
formats: PBM (black and white), PGM (grayscale), PPM (color), and PAM (black
and white, grayscale, or color, as indicated by the image header).  Both "raw"
(binary) and "plain" (ASCII) files can be read and written.  Both 8-bit and
16-bit color channels are supported.

The netpbm package is fully compatible with the image package in the standard
library but additionally reproduces the Netpbm library's ability to promote
formats during decode.  That is, a program that expects to read a grayscale
image can also be given a black-and-white image, and a program that expects to
read a color image can also be given either a grayscale or a black-and-white
image.

The Netpbm home page is at http://netpbm.sourceforge.net/.
*/
package netpbm

import (
	"bufio"
	"errors"
	"fmt"
	"image"
	"image/color"
	"io"
	"math"
	"strconv"
	"strings"
	"unicode"

	"github.com/spakin/netpbm/npcolor"
)

var (
	// ErrParsing indicates the Netpbm image could not be parsed.
	ErrParsing = errors.New("parse error")

	// ErrRejected indicates the supplied DecodeOptions reject this image.
	// As a special case, it also indicates that the image require more
	// data bytes than can be represented by an int.
	ErrRejected = errors.New("rejected by decode options")
)

// A netpbmReader extends bufio.Reader with the ability to read bytes
// and numbers while skipping over comments.
type netpbmReader struct {
	*bufio.Reader       // Inherit Read, UnreadByte, etc.
	err           error // Sticky error state
}

// newNetpbmReader allocates, initializes, and returns a new netpbmReader.
func newNetpbmReader(r *bufio.Reader) *netpbmReader {
	return &netpbmReader{Reader: r}
}

// Err returns the netpbmReader's current error state.
func (nr netpbmReader) Err() error {
	return nr.err
}

// GetNextByteAsRune returns the next byte, cast to a rune, or 0 on error (and
// errors are sticky).
func (nr *netpbmReader) GetNextByteAsRune() rune {
	if nr.err != nil {
		return 0
	}
	var b byte
	b, nr.err = nr.ReadByte()
	if nr.err != nil {
		return 0
	}
	return rune(b)
}

// GetLineAsKeyValue returns the next line, split into a space-separated key
// and a value or nil on error.  Errors are sticky.
func (nr *netpbmReader) GetLineAsKeyValue() []string {
	// Read a line.
	if nr.err != nil {
		return nil
	}
	var s string
	s, nr.err = nr.ReadString('\n')
	if nr.err != nil {
		return nil
	}

	// Split the string into a key and a value.  As a special case "#"
	// counts as a key, and everything following it is a comment.
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	if s[0] == '#' {
		return []string{"#", strings.TrimSpace(s[1:])}
	}
	fs := strings.SplitN(s, " ", 2)
	if len(fs) == 1 {
		return []string{fs[0], ""}
	}
	return []string{fs[0], strings.TrimSpace(fs[1])}
}

// GetNextInt returns the next positive base-10 integer read from a
// netpbmReader, skipping preceding whitespace and comments.  On error, it
// leaves the reader in the error state.  An EOF that occurs *after* the
// integer is not considered an error.
func (nr *netpbmReader) GetNextInt() int {
	// Find the first digit.
	var c rune
	for nr.err == nil && !unicode.IsDigit(c) {
		for c = nr.GetNextByteAsRune(); unicode.IsSpace(c); c = nr.GetNextByteAsRune() {
		}
		if c == '#' {
			// Comment -- discard the rest of the line.
			for c = nr.GetNextByteAsRune(); c != '\n'; c = nr.GetNextByteAsRune() {
			}
		}
	}
	if nr.err != nil {
		if nr.err == io.EOF {
			// Return a better error message than just "EOF".
			nr.err = fmt.Errorf("unexpected end of file: %w", ErrParsing)
		}
		return -1
	}

	// Read while we have base-10 digits.
	vStr := make([]rune, 0, 20)
	vStr = append(vStr, c)
	for c = nr.GetNextByteAsRune(); unicode.IsDigit(c); c = nr.GetNextByteAsRune() {
		vStr = append(vStr, c)
	}
	switch nr.err {
	case nil:
		// No error: un-read the non-digit we accidentally read.
		nr.err = nr.UnreadByte()
		if nr.err != nil {
			return -1
		}
	case io.EOF:
		// Input stream ended with the number: clear the error status.
		nr.err = nil
	default:
		// Unexpected error: fail.
		return -1
	}

	// Return the resulting int.
	value, err := strconv.Atoi(string(vStr))
	if err != nil {
		nr.err = err
		return -1
	}
	return value
}

// GetIntsAndComments returns n integers and a list of comments encountered
// along the way.  Comments discard the initial "#" and up to one subsequent
// whitespace character as well as the final carriage return and/or line feed.
func (nr *netpbmReader) GetIntsAndComments(n int) ([]int, []string, error) {
	// Initialize a state machine.
	digits := make([]rune, 0, 20)    // Current number as a list of digit runes
	numbers := make([]int, 0, n)     // All numbers
	cmt := make([]rune, 0, 100)      // Current comment
	comments := make([]string, 0, 1) // All strings
	const (
		InSpace = iota
		InDigit
		InComment
	)
	state := InSpace  // Current state
	var prevState int // Previous state (restored after a comment)

	// Process one rune at a time.
	var c rune
RuneLoop:
	for {
		switch state {
		case InSpace:
			// Skip spaces.
			for c = nr.GetNextByteAsRune(); unicode.IsSpace(c); c = nr.GetNextByteAsRune() {
			}
			if c >= '0' && c <= '9' {
				state = InDigit
				digits = digits[:0]
				digits = append(digits, c)
			} else if c == '#' {
				state = InComment
				prevState = InSpace
			} else if c == 0 {
				return nil, nil, fmt.Errorf("unexpected EOF in Netpbm header: %w", ErrParsing)
			} else {
				return nil, nil, fmt.Errorf("unexpected header character %q: %w", c, ErrParsing)
			}

		case InDigit:
			// Read a base-10 number.
			for c = nr.GetNextByteAsRune(); c >= '0' && c <= '9'; c = nr.GetNextByteAsRune() {
				digits = append(digits, c)
			}
			if unicode.IsSpace(c) {
				state = InSpace
				num, err := strconv.Atoi(string(digits))
				if err != nil {
					return nil, nil, err
				}
				numbers = append(numbers, num)
				if len(numbers) == n {
					return numbers, comments, nil
				}
			} else if c == '#' {
				state = InComment
				prevState = InDigit
			} else if c == 0 {
				return nil, nil, fmt.Errorf("unexpected EOF in Netpbm header: %w", ErrParsing)
			} else {
				return nil, nil, fmt.Errorf("unexpected header character %q: %w", c, ErrParsing)
			}

		case InComment:
			// Append to the current comment until we reach the end
			// of the line.
			for c = nr.GetNextByteAsRune(); c != '\n' && c != '\r'; c = nr.GetNextByteAsRune() {
				cmt = append(cmt, c)
			}
			if len(cmt) > 0 && unicode.IsSpace(cmt[0]) {
				cmt = cmt[1:]
			}
			comments = append(comments, string(cmt))
			cmt = cmt[:0]
			state = prevState
			prevState = InComment

		default:
			break RuneLoop
		}
	}
	return nil, nil, fmt.Errorf("unexpected EOF in Netpbm header: %w", ErrParsing)
}

// GetASCIIData reads ASCII base-10 integers until the input array is filled.
// It returns a success code.
func (nr *netpbmReader) GetASCIIData(maxVal int, data []uint8) bool {
	// Read ASCII base-10 integers until no more remain.
	if maxVal < 256 {
		for i := 0; i < len(data); i++ {
			val := nr.GetNextInt()
			switch {
			case nr.Err() != nil:
				return false
			case val < 0 || val > maxVal:
				return false
			default:
				data[i] = uint8(val)
			}
		}
	} else {
		for i := 0; i < len(data); i += 2 {
			val := nr.GetNextInt()
			switch {
			case nr.Err() != nil:
				return false
			case val < 0 || val > maxVal:
				return false
			default:
				data[i] = uint8(val >> 8)
				data[i+1] = uint8(val)
			}
		}
	}
	return true
}

// A netpbmHeader encapsulates the components of an image header.
type netpbmHeader struct {
	Magic     string   // Two-character magic value (e.g., "P6" for PPM)
	Width     int      // Image width in pixels
	Height    int      // Image height in pixels
	Depth     int      // Image pixel depth in bytes
	Maxval    int      // Maximum channel value (0-65535)
	TupleType string   // Image tuple type ("RGB_ALPHA", etc.)
	Comments  []string // Aggregated list of comment lines
}

// productInRange returns true if a sequence of ints can be multiplied without
// integer wraparound.  This is a helper method for Validate.
func (nh netpbmHeader) productInRange(x int, ys ...int) bool {
	if x == 0 {
		return true
	}
	for _, y := range ys {
		if y == 0 {
			return true
		}
		z := x * y
		if (z < 0) == ((x < 0) != (y < 0)) {
			if z/y == x {
				x = z
				continue
			}
		}
		return false
	}
	return true
}

// Validate returns a non-nil error if a netpbmHeader is invalid,
func (nh netpbmHeader) Validate() error {
	// Ensure that each field lies within its valid range.
	switch {
	case nh.Width < 1:
		return fmt.Errorf("width (%d) is nonpositive: %w", nh.Width, ErrParsing)
	case nh.Height < 1:
		return fmt.Errorf("height (%d) is nonpositive: %w", nh.Height, ErrParsing)
	case nh.Depth < 1:
		return fmt.Errorf("depth (%d) is nonpositive: %w", nh.Depth, ErrParsing)
	case nh.Maxval < 1 || nh.Maxval > 65535:
		return fmt.Errorf("maximum channel value (%d) lies outside [1, 65535]: %w", nh.Maxval, ErrParsing)
	}

	// Ensure that width*height*depth*|maxval| does not overflow an int.
	mvBytes := 1
	if nh.Maxval > 255 {
		mvBytes = 2
	}
	if !nh.productInRange(nh.Width, nh.Height, nh.Depth, mvBytes) {
		return fmt.Errorf("width (%d) * height (%d) * depth (%d) * |maxval| (%d) overflows int (%d): %w",
			nh.Width, nh.Height, nh.Depth, mvBytes, math.MaxInt, ErrRejected)
	}
	return nil
}

// DataBytes returns the number of bytes that are needed to store the image
// data.  We know from a prior call to Validate that the number of bytes will
// not overflow an int.  DataBytes accepts a DecodeOptions because
// DecodeOptions may specify a format promotion that will increase the byte
// count.
func (nh netpbmHeader) DataBytes(opts *DecodeOptions) int {
	// Compute the maximum depth between the original and the target image.
	depth := nh.Depth
	switch opts.Target {
	case PBM, PGM:
		if depth < 1 {
			depth = 1
		}
	case PPM:
		if depth < 3 {
			depth = 3
		}
	}

	// Compute the maximum number of bytes needed to represent the maximum
	// channel value in either the original or the target image.
	mvBytes := 1
	switch {
	case nh.Maxval > 255:
		mvBytes = 2
	case (nh.Magic == "P1" || nh.Magic == "P4") && opts.Target != PBM && opts.PBMMaxValue > 255:
		mvBytes = 2
	}

	// Compute and return the number of data bytes.
	nBytes := nh.Width * nh.Height * depth * mvBytes
	return nBytes
}

// getMagic is a helper function for GetNetpbmHeader that returns a Netpbm
// magic pattern: "P" followed by a digit followed by a whitespace character.
// Bounds-checking is performed on the digit.  getMagic returns the magic value
// and a success code.
func (nr *netpbmReader) getMagic(min, max rune) (string, bool) {
	rune1 := nr.GetNextByteAsRune()
	if rune1 != 'P' {
		return "", false
	}
	rune2 := nr.GetNextByteAsRune()
	if rune2 < min || rune2 > max {
		return "", false
	}
	if !unicode.IsSpace(nr.GetNextByteAsRune()) {
		return "", false
	}
	return string(rune1) + string(rune2), true
}

// GetNetpbmHeader parses the entire header (PBM, PGM, or PPM; raw or
// plain) and returns it as a netpbmHeader.
func (nr *netpbmReader) GetNetpbmHeader() (netpbmHeader, error) {
	var header netpbmHeader

	// Read the magic value and skip the following whitespace.
	var ok bool
	header.Magic, ok = nr.getMagic('1', '6')
	if !ok {
		return netpbmHeader{}, fmt.Errorf("invalid Netpbm header: %w", ErrParsing)
	}

	// PBM files (raw or plain) don't specify a maximum channel.  All other
	// formats do.
	switch header.Magic {
	case "P1", "P4":
		header.Maxval = 1
		nums, comments, err := nr.GetIntsAndComments(2)
		if err != nil {
			return netpbmHeader{}, err
		}
		header.Width = nums[0]
		header.Height = nums[1]
		header.Comments = comments

	default:
		nums, comments, err := nr.GetIntsAndComments(3)
		if err != nil {
			return netpbmHeader{}, err
		}
		header.Width = nums[0]
		header.Height = nums[1]
		header.Maxval = nums[2]
		header.Comments = comments
	}

	// Set the depth appropriately.  PPM and Plain PPM have depth 3; PGM
	// and PBM have depth 1.
	switch header.Magic {
	case "P3", "P6":
		header.Depth = 3
	default:
		header.Depth = 1
	}

	// Reject erroneous headers.
	if nr.Err() != nil {
		return netpbmHeader{}, nr.Err()
	}
	err := header.Validate()
	if err != nil {
		return netpbmHeader{}, err
	}

	// Return the header and a success status.
	return header, nil
}

// An Image extends image.Image to include a few extra methods.
type Image interface {
	image.Image                             // At, Bounds, and ColorModel
	MaxValue() uint16                       // Maximum value on each color channel
	Format() Format                         // Netpbm format
	HasAlpha() bool                         // true=alpha channel; false=no alpha channel
	Opaque() bool                           // Report whether the image is fully opaque
	PixOffset(x, y int) int                 // Find (x, y) in pixel data
	Set(x, y int, c color.Color)            // Set a pixel to a color
	SubImage(r image.Rectangle) image.Image // Portion of the image visible through r
}

// A Format represents a specific Netpbm format.
type Format int

// Define a symbol for each supported Netpbm format.
const (
	PNM Format = iota // Portable Any Map (any of PBM, PGM, or PPM)
	PBM               // Portable Bit Map (black and white)
	PGM               // Portable Gray Map (grayscale)
	PPM               // Portable Pixel Map (color)
	PAM               // Portable Arbitrary Map (B&W, grayscale, or color with optional alpha)
)

// String outputs the name of a Netpbm format.
func (f Format) String() string {
	switch f {
	case PNM:
		return "PNM"
	case PBM:
		return "PBM"
	case PGM:
		return "PGM"
	case PPM:
		return "PPM"
	case PAM:
		return "PAM"
	default:
		return fmt.Sprintf("%%!s(netpbm.Format=%d)", f)
	}
}

// DecodeOptions represents a list of options for decoding a Netpbm file.
type DecodeOptions struct {
	Target      Format // Netpbm format to return
	Exact       bool   // true=allow only Target; false=promote lesser formats
	PBMMaxValue uint16 // Maximum channel value to use when promoting a PBM image (0=default)
	DataLimit   int    // Cap on the number of data bytes the image is allowed to allocate
}

// DecodeConfigWithComments returns image metadata without decoding the entire
// image.  Unlike Decode, it also returns any comments appearing in the file.
// Pass in a bufio.Reader if you intend to read data following the image
// header.
func DecodeConfigWithComments(r io.Reader) (image.Config, []string, error) {
	// Peek at the file's magic number.
	rr, ok := r.(*bufio.Reader)
	if !ok {
		rr = bufio.NewReader(r)
	}
	magic, err := rr.Peek(2)
	if err != nil {
		return image.Config{}, nil, err
	}

	// Invoke the decode function corresponding to the magic number.
	if magic[0] != 'P' {
		return image.Config{}, nil, fmt.Errorf("not a Netpbm image: %w", ErrParsing)
	}
	switch magic[1] {
	case '1', '4':
		// PBM
		img, hdr, err := decodeConfigPBMWithHeader(rr, nil)
		return img, hdr.Comments, err
	case '2', '5':
		// PGM
		img, hdr, err := decodeConfigPGMWithHeader(rr, nil)
		return img, hdr.Comments, err
	case '3', '6':
		// PPM
		img, hdr, err := decodeConfigPPMWithHeader(rr, nil)
		return img, hdr.Comments, err
	case '7':
		// PAM
		img, hdr, err := decodeConfigPAMWithHeader(rr, nil)
		return img, hdr.Comments, err
	default:
		// None of the above
		return image.Config{}, nil, fmt.Errorf("unrecognized magic sequence %q: %w", string(magic), ErrParsing)
	}
}

// DecodeConfig returns image metadata without decoding the entire image.  Pass
// in a bufio.Reader if you intend to read data following the image header.
func DecodeConfig(r io.Reader) (image.Config, error) {
	cfg, _, err := DecodeConfigWithComments(r)
	return cfg, err
}

// DecodeWithComments reads a Netpbm image from r and returns it as an Image.
// Unlike Decode, it also returns any comments appearing in the file.  Pass in
// a bufio.Reader if you intend to read data following the image.
func DecodeWithComments(r io.Reader, opts *DecodeOptions) (Image, []string, error) {
	// Peek at the file's magic number.
	rr, ok := r.(*bufio.Reader)
	if !ok {
		rr = bufio.NewReader(r)
	}
	magic, err := rr.Peek(2)
	if err != nil {
		return nil, nil, err
	}
	if magic[0] != 'P' {
		return nil, nil, fmt.Errorf("not a Netpbm image: %w", ErrParsing)
	}

	// Provide default options.
	var o DecodeOptions
	if opts != nil {
		o = *opts
	}
	if o.PBMMaxValue == 0 {
		o.PBMMaxValue = 255
	}
	if o.Exact && o.Target == PNM {
		// PNM isn't its own format so it doesn't make sense to try to
		// read exactly a PNM file.
		panic(fmt.Sprintf("Exact=true is incompatible with Target=PNM"))
	}

	// Invoke the decode function corresponding to the magic number.
	var img image.Image   // Image to return
	var hdr netpbmHeader  // Netpbm header information
	var comments []string // Comments appearing in the image header
	errReject := func(format string) error {
		return fmt.Errorf("cannot accept a %s image: %w", format, ErrRejected)
	}
	switch magic[1] {
	case '1':
		// Plain PBM
		if o.Exact && o.Target != PBM {
			return nil, nil, errReject("PBM")
		}
		img, hdr, err = decodePBMPlainWithHeader(rr, opts)
		comments = hdr.Comments
	case '2':
		// Plain PGM
		if o.Exact && o.Target != PGM {
			return nil, nil, errReject("PGM")
		}
		img, hdr, err = decodePGMPlainWithHeader(rr, opts)
		comments = hdr.Comments
	case '3':
		// Plain PPM
		if o.Exact && o.Target != PPM {
			return nil, nil, errReject("PPM")
		}
		img, hdr, err = decodePPMPlainWithHeader(rr, opts)
		comments = hdr.Comments
	case '4':
		// Raw PBM
		if o.Exact && o.Target != PBM {
			return nil, nil, errReject("PBM")
		}
		img, hdr, err = decodePBMWithHeader(rr, opts)
		comments = hdr.Comments
	case '5':
		// Raw PGM
		if o.Exact && o.Target != PGM {
			return nil, nil, errReject("PGM")
		}
		img, hdr, err = decodePGMWithHeader(rr, opts)
		comments = hdr.Comments
	case '6':
		// Raw PPM
		if o.Exact && o.Target != PPM {
			return nil, nil, errReject("PPM")
		}
		img, hdr, err = decodePPMWithHeader(rr, opts)
		comments = hdr.Comments
	case '7':
		// PAM
		img, hdr, err = decodePAMWithHeader(rr, opts)
		if err != nil {
			return nil, nil, err
		}
		if o.Exact && img.(Image).Format() != o.Target {
			e := errReject(fmt.Sprintf("%s-flavored PAM", img.(Image).Format()))
			return nil, nil, e
		}
		comments = hdr.Comments
	default:
		// None of the above
		return nil, nil, fmt.Errorf("unrecognized magic sequence %q: %w", string(magic), ErrParsing)
	}
	if err != nil {
		return nil, nil, err
	}

	// A PAM target accepts any image type as is.
	nimg := img.(Image)
	if o.Target == PAM {
		return nimg, comments, nil
	}

	// A PNM target accepts any images as is, except that it discards the
	// alpha channel.
	if o.Target == PNM {
		if !nimg.HasAlpha() {
			return nimg, comments, nil
		}
		var ok bool
		nimg, ok = RemoveAlpha(nimg)
		if ok {
			return nimg, comments, nil
		}
		panic(fmt.Sprintf("Failed to remove the alpha channel"))
	}

	// If requested, promote the image to a richer format.  We've already
	// rejected the case of a mismatch when mismatches are forbidden.
	if nimg.Format() > o.Target {
		return nil, nil, fmt.Errorf("cannot demote a %s image to a %s image: %w", nimg.Format(), o.Target, ErrRejected)
	}
	for nimg.Format() < o.Target {
		switch nimg.Format() {
		case PBM:
			mVal := o.PBMMaxValue
			if mVal < 256 {
				nimg = nimg.(*BW).PromoteToGrayM(uint8(mVal))
			} else {
				nimg = nimg.(*BW).PromoteToGrayM32(mVal)
			}
		case PGM:
			if nimg.MaxValue() < 256 {
				nimg = nimg.(*GrayM).PromoteToRGBM()
			} else {
				nimg = nimg.(*GrayM32).PromoteToRGBM64()
			}
		default:
			panic("Attempted to promote a format other than PBM or PGM")
		}
	}
	return nimg, comments, nil
}

// Decode reads a Netpbm image from r and returns it as an Image.  Pass in a
// bufio.Reader if you intend to read data following the image.
func Decode(r io.Reader, opts *DecodeOptions) (Image, error) {
	img, _, err := DecodeWithComments(r, opts)
	return img, err
}

// EncodeOptions represents a list of options for writing a Netpbm file.
type EncodeOptions struct {
	Format    Format   // Netpbm format
	MaxValue  uint16   // Maximum value for each color channel (ignored for PBM)
	Plain     bool     // true="plain" (ASCII); false="raw" (binary)
	TupleType string   // Image tuple type for a PAM image (RGB_ALPHA, etc.)
	Comments  []string // Header comments, with no leading "#" or trailing newlines
}

// inferTupleType maps a color model to a tuple-type string.
func inferTupleType(m color.Model) string {
	// Convert a dummy color to the given model and from that to
	// red, green, blue, and alpha values.
	c := m.Convert(dummyColor{})
	r, g, b, a := c.RGBA()

	// Infer the tuple type from the resulting color.
	tt := "RGB"
	if r == g && g == b {
		// If all colors equal 0 or max, assume black and white.
		// Otherwise, assume grayscale.
		if r == 0 || r == a {
			tt = "BLACKANDWHITE"
		} else {
			tt = "GRAYSCALE"
		}
	}
	if a < 0xffff {
		tt += "_ALPHA"
	}
	return tt
}

// tupleTypeToFormat maps a tuple-type string to a Netpbm format.
func tupleTypeToFormat(tt string) Format {
	switch tt {
	case "BLACKANDWHITE":
		return PBM
	case "GRAYSCALE":
		return PGM
	case "RGB":
		return PPM
	default:
		return PAM
	}
}

// Encode writes an arbitrary image in any of the Netpbm formats.  Given an
// opts.Format of PNM, use the image's Format if img is a Netpbm image or PPM
// if not.  Given an opts.MaxValue of 0, use the image's MaxValue if img is a
// Netpbm image or 255 if not.  Given a nil opts, assign Format as if it were
// PNM and MaxValue as if it were 0.
func Encode(w io.Writer, img image.Image, opts *EncodeOptions) error {
	// Start by copying opts if provided or initializing a new set of
	// EncodeOptions if not.
	var o EncodeOptions
	if opts != nil {
		o = *opts
	}

	// If TupleType is not specified, infer it from the image type.
	if o.TupleType == "" {
		o.TupleType = inferTupleType(img.ColorModel())
	}

	// If Format is PNM (the zero value), replace it with an intelligently
	// selected Netpbm format.
	if o.Format == PNM {
		switch img := img.(type) {
		case Image:
			o.Format = img.Format()
		default:
			o.Format = tupleTypeToFormat(o.TupleType)
		}
	}

	// If MaxValue is 0, replace it with an intelligently selected maximum
	// value.
	if o.MaxValue == 0 {
		switch img := img.(type) {
		case Image:
			o.MaxValue = img.MaxValue()
		default:
			o.MaxValue = 255
		}
	}

	// Encode the image using the specified format and options.
	switch o.Format {
	case PPM:
		return encodePPM(w, img, &o)
	case PGM:
		return encodePGM(w, img, &o)
	case PBM:
		return encodePBM(w, img, &o)
	case PAM:
		return encodePAM(w, img, &o)
	default:
		panic(fmt.Sprintf("Invalid Netpbm format specified (%s)", o.Format))
	}
}

// writePlainData writes numbers read from a channel as base-10 strings, at
// most 70 characters per line.
func writePlainData(w io.Writer, ch chan uint16) error {
	var line string
	for s := range ch {
		word := fmt.Sprintf("%d ", s)
		if len(line)+len(word) <= 70 {
			line += word
		} else {
			lineBytes := []byte(line)
			lineBytes[len(lineBytes)-1] = '\n'
			_, err := w.Write(lineBytes)
			if err != nil {
				return err
			}
			line = word
		}

	}
	if line != "" {
		lineBytes := []byte(line)
		lineBytes[len(lineBytes)-1] = '\n'
		_, err := w.Write(lineBytes)
		if err != nil {
			return err
		}
	}
	return nil
}

// writeRawData writes numbers read from a channel as bytes, either uint8s (if
// wd = 1) or uint16s (if wd = 2).
func writeRawData(w io.Writer, ch chan uint16, wd int) error {
	var err error
	wb, ok := w.(*bufio.Writer)
	if !ok {
		wb = bufio.NewWriter(w)
	}
	switch wd {
	case 1:
		for s := range ch {
			err = wb.WriteByte(uint8(s))
			if err != nil {
				return err
			}
		}
	case 2:
		for s := range ch {
			err = wb.WriteByte(uint8(s >> 8))
			if err != nil {
				return err
			}
			err = wb.WriteByte(uint8(s))
			if err != nil {
				return err
			}
		}
	default:
		panic("writeRawData was given an invalid byte width")
	}
	wb.Flush()
	return nil
}

// RemoveAlpha removes the alpha channel from a Netpbm image.  It returns a new
// image and a success code.  If the input image does not have an alpha
// channel, this is considered failure.
func RemoveAlpha(img Image) (Image, bool) {
	// Allocate a new image.
	if !img.HasAlpha() {
		return nil, false
	}
	var nimg Image
	r := img.Bounds()
	switch img.ColorModel().(type) {
	case npcolor.RGBAMModel:
		nimg = NewRGBM(r, uint8(img.MaxValue()))
	case npcolor.RGBAM64Model:
		nimg = NewRGBM64(r, img.MaxValue())
	case npcolor.GrayAMModel:
		nimg = NewGrayM(r, uint8(img.MaxValue()))
	case npcolor.GrayAM48Model:
		nimg = NewGrayM32(r, img.MaxValue())
	default:
		panic(fmt.Sprintf("Removing the alpha channel from a %s image is not yet implemented", img.Format()))
	}

	// Copy the old image to the new pixel-by-pixel.
	ul := r.Min
	lr := r.Max
	for j := ul.Y; j <= lr.Y; j++ {
		for i := ul.X; i <= lr.X; i++ {
			nimg.Set(i, j, img.At(i, j))
		}
	}
	return nimg, true
}

// AddAlpha adds an alpha channel to a Netpbm image.  It returns a new image
// and a success code.  If the input image already has an alpha channel, this
// is considered failure.
func AddAlpha(img Image) (Image, bool) {
	// Allocate a new image.
	if img.HasAlpha() {
		return nil, false
	}
	var nimg Image
	r := img.Bounds()
	switch img.ColorModel().(type) {
	case npcolor.RGBMModel:
		nimg = NewRGBAM(r, uint8(img.MaxValue()))
	case npcolor.RGBM64Model:
		nimg = NewRGBAM64(r, img.MaxValue())
	default:
		panic(fmt.Sprintf("Adding an alpha channel to a %s image is not yet implemented", img.Format()))
	}

	// Copy the old image to the new pixel-by-pixel.
	ul := r.Min
	lr := r.Max
	for j := ul.Y; j <= lr.Y; j++ {
		for i := ul.X; i <= lr.X; i++ {
			nimg.Set(i, j, img.At(i, j))
		}
	}
	return nimg, true
}
