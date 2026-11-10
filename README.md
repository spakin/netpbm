netpbm
======

[![GitHub Actions](https://github.com/spakin/netpbm/actions/workflows/go.yml/badge.svg)](https://github.com/spakin/netpbm/actions)
[![Go Report Card](https://goreportcard.com/badge/github.com/spakin/netpbm)](https://goreportcard.com/report/github.com/spakin/netpbm)
[![Go Reference](https://pkg.go.dev/badge/github.com/spakin/netpbm.svg)](https://pkg.go.dev/github.com/spakin/netpbm)

Introduction
------------

`netpbm` is a package for the [Go programming language](http://go.dev/) that implements image decoders and encoders for the [Netpbm image formats](http://netpbm.sourceforge.net/doc/#formats).  The package supports all of the following:

* All of the Netpbm image formats:

  - [PBM](http://netpbm.sourceforge.net/doc/pbm.html) (portable bitmap): black and white only
  - [PGM](http://netpbm.sourceforge.net/doc/pgm.html) (portable graymap): grayscale
  - [PPM](http://netpbm.sourceforge.net/doc/ppm.html) (portable pixmap): color
  - [PAM](http://netpbm.sourceforge.net/doc/pam.html) (portable arbitrary map): alpha

* Both "raw" (binary) and "plain" (ASCII) files

* Both 8-bit and 16-bit color channels

* Any maximum per-color-channel value (up to what the given number of bits can represent)

* Full compatibility with Go's [`image`](https://pkg.go.dev/image) package

  - Implements the [`image.Image`](https://pkg.go.dev/image#Image) interface
  - Additionally defines `Opaque`, `PixOffset`, `Set`, and `Subimage` methods (and color-model-specific variants of `At` and `Set`), like most of Go's standard image types

* Automatic promotion of image formats, if desired

That last feature means that a program that expects to read a grayscale image can also be given a black-and-white image, and a program that expects to read a color image can also be given either a grayscale or a black-and-white image.

Installation
------------

`netpbm` is a Go module so it can be installed by running

```bash
go get github.com/spakin/netpbm
```
on the command line.

Usage
-----

`netpbm` works just like the standard [`image/gif`](https://pkg.go.dev/image/gif), [`image/jpeg`](https://pkg.go.dev/image/jpeg), and [`image/png`](https://pkg.go.dev/image/png) packages in that

    import (
        _ "github.com/spakin/netpbm"
    )

will enable [`image.Decode`](https://pkg.go.dev/image#Decode) to import Netpbm image formats.

Various package-specific functions, types, interfaces, and methods are available only with a normal (not "`_`") `import`.  A normal `import` is needed both to export Netpbm images and to exert more precise control over the Netpbm variants that are allowed to be imported.  See the [`netpbm` API documentation](https://pkg.go.dev/github.com/spakin/netpbm) for details.

Security Considerations
-----------------------

A malicious user can construct a Netpbm header that corresponds to an image so large that the Go program will exhaust all of its memory allocating sufficient space.  For example, a PPM file that begins with
```
P6
1000000000 1000000000
65535
```
will cause the application to try to allocate 1,000,000,000⋅1,000,000,000⋅3⋅2 = 6 exabytes of memory—even if the header is not actually followed by that much data—and crash from an out-of-memory error.

The [solution proposed in the `image` documentation](https://pkg.go.dev/image#hdr-Security_Considerations) (q.v.) is first to call `image.DecodeConfig`.  The image dimensions can then be inspected, and excessively large images can be rejected.  While this is still the most portable solution as it applies to all image formats, `netpbm` provides a more convenient solution specific to Netpbm images:  `netpbm.Decode` and `netpbm.DecodeWithComments` accept a `netpbm.DecodeOptions` structure, which includes a `DataLimit` field.  If an image requires more than `DataLimit` bytes of data, an error code is returned.  The application can handle that error like any other and safely reject the input image.

One caveat is that if the `netpbm.DecodeOptions` specifies format promotion via the `Target` field, `netpbm` will need to hold both the original and promoted image in memory concurrently.  In this case, `DataLimit` should be reduced accordingly (but it's best to set it much lower than the available memory to begin with).


Author
------

[Scott Pakin](http://www.pakin.org/~scott/), *scott-npbm@pakin.org*
