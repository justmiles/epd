package display

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"io/ioutil"
	"net/http"
	"net/url"
	"os"
	"strings"

	"github.com/disintegration/imaging"
	"github.com/fogleman/gg"
	"github.com/golang/freetype/truetype"
	"github.com/justmiles/epd/lib/epd7in5v2"
	"github.com/justmiles/epd/lib/panel"
	"golang.org/x/image/font/gofont/goregular"
)

// LocalDisplay implements Service on top of a panel.Panel.
type LocalDisplay struct {
	panel panel.Panel
}

// NewLocalDisplay creates a new local display service for the given device.
func NewLocalDisplay(device string) (*LocalDisplay, error) {
	if device != "epd7in5v2" {
		return nil, fmt.Errorf("device %s is not supported", device)
	}

	p, err := epd7in5v2.NewPanel()
	if err != nil {
		return nil, fmt.Errorf("failed to initialize EPD hardware: %w", err)
	}

	return NewLocalDisplayWithPanel(p), nil
}

// NewLocalDisplayWithPanel creates a local display service driving p.
func NewLocalDisplayWithPanel(p panel.Panel) *LocalDisplay {
	return &LocalDisplay{panel: p}
}

// HardwareInit initializes (wakes) the display hardware.
func (l *LocalDisplay) HardwareInit() error {
	return l.panel.Init()
}

// Width returns the panel width in pixels.
func (l *LocalDisplay) Width() int { return l.panel.Width() }

// Height returns the panel height in pixels.
func (l *LocalDisplay) Height() int { return l.panel.Height() }

// DisplayImage accepts raw PNG data and displays it on the EPD.
func (l *LocalDisplay) DisplayImage(pngData []byte) error {
	img, err := png.Decode(bytes.NewReader(pngData))
	if err != nil {
		return fmt.Errorf("failed to decode PNG: %w", err)
	}

	w, h := l.panel.Width(), l.panel.Height()
	return l.panel.Refresh(panel.FromImage(processImage(img, w, h), w, h))
}

// DisplayImageFromFile reads an image from a file path or URL and displays it.
func (l *LocalDisplay) DisplayImageFromFile(filePath string) error {
	pngData, err := ReadImageFile(filePath, l.panel.Width(), l.panel.Height())
	if err != nil {
		return err
	}
	return l.DisplayImage(pngData)
}

// DisplayText renders text and displays it on the EPD.
func (l *LocalDisplay) DisplayText(text string) error {
	w, h := l.panel.Width(), l.panel.Height()
	img, err := renderText(text, w, h)
	if err != nil {
		return err
	}

	return l.panel.Refresh(panel.FromImage(img, w, h))
}

// Clear clears the EPD to white.
func (l *LocalDisplay) Clear() error {
	return l.panel.Clear()
}

// Sleep puts the EPD into sleep mode.
func (l *LocalDisplay) Sleep() error {
	return l.panel.Sleep()
}

// Close releases resources. For local display, this is a no-op.
func (l *LocalDisplay) Close() error {
	return nil
}

// --- Shared image processing utilities ---

// ReadImageFile reads an image from a file path or URL and returns PNG-encoded bytes.
func ReadImageFile(filePath string, width, height int) ([]byte, error) {
	// If this is a URL, download it
	if isValidURL(filePath) {
		tmpfile, err := ioutil.TempFile("", "epd-image")
		if err != nil {
			return nil, err
		}
		defer os.Remove(tmpfile.Name())

		err = downloadFile(filePath, tmpfile.Name())
		if err != nil {
			return nil, err
		}
		filePath = tmpfile.Name()
	}

	img, err := imaging.Open(filePath, imaging.AutoOrientation(true))
	if err != nil {
		return nil, fmt.Errorf("failed to open image: %w", err)
	}

	processed := processImage(img, width, height)

	var buf bytes.Buffer
	if err := png.Encode(&buf, processed); err != nil {
		return nil, fmt.Errorf("failed to encode PNG: %w", err)
	}

	return buf.Bytes(), nil
}

func processImageNRGBA(img *image.NRGBA, width, height int) *image.NRGBA {
	// Rotate if necessary
	if img.Bounds().Max.X == height && img.Bounds().Max.Y == width {
		img = imaging.Rotate90(img)
	}

	// Resize to match display dimensions
	img = imaging.Resize(img, width, height, imaging.Lanczos)

	// Greyscale and enhance
	img = imaging.Grayscale(img)
	img = imaging.AdjustContrast(img, 20)
	img = imaging.Sharpen(img, 2)

	return img
}

func processImage(img image.Image, width, height int) image.Image {
	nrgba := imaging.Clone(img)
	return processImageNRGBA(nrgba, width, height)
}

func renderText(text string, epdWidth, epdHeight int) (image.Image, error) {
	dc := gg.NewContext(epdWidth, epdHeight)

	// Set Background Color
	dc.SetRGB(1, 1, 1)
	dc.Clear()

	// Set font color
	dc.SetColor(color.Black)
	dc.Fill()
	dc.SetRGB(0, 0, 0)

	var (
		maxWidth, maxHeight           float64 = float64(epdWidth), float64(epdHeight)
		fontSize                      float64 = 300
		fontSizeReduction             float64 = 0.95
		fontSizeMinimum               float64 = 10
		lineSpacing                   float64 = 1
		measuredWidth, measuredHeight float64
	)

	font, err := truetype.Parse(goregular.TTF)
	if err != nil {
		return nil, err
	}
	for {
		face := truetype.NewFace(font, &truetype.Options{Size: fontSize})
		dc.SetFontFace(face)

		stringLines := dc.WordWrap(text, maxWidth)
		measuredWidth, measuredHeight = dc.MeasureMultilineString(strings.Join(stringLines, "\n"), lineSpacing)

		if measuredWidth < maxWidth && measuredHeight <= maxHeight {
			break
		} else {
			fontSize = fontSize * fontSizeReduction
		}

		if fontSize < fontSizeMinimum {
			return nil, fmt.Errorf("unable to fit text on screen: \n %s", text)
		}
	}

	dc.DrawStringWrapped(text, 0, (maxHeight-measuredHeight)/2-(fontSize/4), 0, 0, maxWidth, lineSpacing, gg.AlignCenter)
	return dc.Image(), nil
}

func downloadFile(fullURLFile, localFilePath string) error {
	file, err := os.Create(localFilePath)
	if err != nil {
		return fmt.Errorf("error creating temporary file: %w", err)
	}
	defer file.Close()

	client := http.Client{
		CheckRedirect: func(r *http.Request, via []*http.Request) error {
			r.URL.Opaque = r.URL.Path
			return nil
		},
	}

	resp, err := client.Get(fullURLFile)
	if err != nil {
		return fmt.Errorf("error downloading image: %w", err)
	}
	defer resp.Body.Close()

	_, err = io.Copy(file, resp.Body)
	if err != nil {
		return fmt.Errorf("error writing image to disk: %w", err)
	}

	return nil
}

func isValidURL(toTest string) bool {
	_, err := url.ParseRequestURI(toTest)
	if err != nil {
		return false
	}

	u, err := url.Parse(toTest)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return false
	}

	return true
}
