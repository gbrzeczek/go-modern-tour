// Check for "Exercise: Images": main must show an image.Image (with
// pic.ShowImage) that encodes to a non-empty picture. The check runs main
// itself and inspects what it prints.
// Needs: methods ColorModel() color.Model, Bounds() image.Rectangle and At(x, y int) color.Color on Image

package main

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	"image/png"
	"io"
	"os"
	"strings"
)

var _ image.Image = Image{} // the check needs Image to be an image.Image

func init() {
	out, msg := tourcheckRunMain()
	os.Stdout.WriteString(out) // the picture, as main would show it
	if msg == "" {
		msg = tourcheckShown(out)
	}
	if msg != "" {
		fmt.Println("FAIL", msg)
		os.Exit(1)
	}
	os.Exit(0)
}

// tourcheckRunMain runs main with its standard output captured.
func tourcheckRunMain() (out, msg string) {
	stdout := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		return "", err.Error()
	}
	done := make(chan string)
	go func() {
		b, _ := io.ReadAll(r)
		done <- string(b)
	}()
	os.Stdout = w
	func() {
		defer func() {
			if p := recover(); p != nil {
				msg = fmt.Sprint("main panicked: ", p)
			}
		}()
		main()
	}()
	os.Stdout = stdout
	w.Close()
	return <-done, msg
}

// tourcheckShown checks main printed one image of non-zero size.
func tourcheckShown(out string) string {
	for _, line := range strings.Split(out, "\n") {
		data, ok := strings.CutPrefix(line, "IMAGE:")
		if !ok {
			continue
		}
		b, err := base64.StdEncoding.DecodeString(data)
		if err != nil {
			return "the image is not valid base64: " + err.Error()
		}
		c, err := png.DecodeConfig(bytes.NewReader(b))
		if err != nil {
			return "the image is not a PNG: " + err.Error()
		}
		if c.Width == 0 || c.Height == 0 {
			return fmt.Sprintf("the image is %dx%d", c.Width, c.Height)
		}
		fmt.Printf("ok   main shows a %dx%d image\n", c.Width, c.Height)
		return ""
	}
	return "main shows no image (call pic.ShowImage with your Image)"
}
