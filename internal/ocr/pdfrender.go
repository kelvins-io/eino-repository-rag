package ocr

import (
	"context"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"

	"github.com/timzifer/cera"
)

// RenderPDFPageToPNG 用纯 Go 渲染器把 PDF 指定页（1-based）光栅化为 PNG 文件，
// 供不支持直接传 PDF 的 Vision OCR 模型（如 PaddleOCR-VL-1.5）逐页识别。
// 返回的图片路径写入 dir，由调用方负责清理目录。
func RenderPDFPageToPNG(ctx context.Context, pdfPath string, page, dpi int, dir string) (string, error) {
	data, err := os.ReadFile(pdfPath)
	if err != nil {
		return "", fmt.Errorf("read pdf: %w", err)
	}
	doc, err := cera.Open(data)
	if err != nil {
		return "", fmt.Errorf("open pdf: %w", err)
	}
	if page < 1 || page > doc.NumPages() {
		return "", fmt.Errorf("pdf page %d out of range (total %d)", page, doc.NumPages())
	}
	p, err := doc.Page(page - 1)
	if err != nil {
		return "", fmt.Errorf("open pdf page %d: %w", page, err)
	}
	defer p.Release()

	if dpi <= 0 {
		dpi = 200
	}
	scale := float64(dpi) / 72.0
	dst := image.NewRGBA(p.Bounds(scale))
	if err := p.Render(ctx, dst, cera.RenderOptions{
		Scale:      scale,
		Background: color.RGBA{255, 255, 255, 255},
	}); err != nil {
		return "", fmt.Errorf("render pdf page %d: %w", page, err)
	}

	out := filepath.Join(dir, fmt.Sprintf("pdf-page-%d.png", page))
	f, err := os.Create(out)
	if err != nil {
		return "", fmt.Errorf("create page image: %w", err)
	}
	defer f.Close()
	if err := png.Encode(f, dst); err != nil {
		return "", fmt.Errorf("encode page image: %w", err)
	}
	return out, nil
}
