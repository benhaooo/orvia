package sandbox

import (
	"context"
	"encoding/base64"
	"fmt"
	"strings"
	"time"

	"orvia/internal/agent"
)

// 发送给模型看图前先在沙箱内缩图：模型厂商本身也会缩放超大图，额外像素只会徒增请求体积。
// 长边限制在 1568 px、总像素约 115 万以内；不带透明通道的图片转为 JPEG。沙箱内的原文件保持不变。
const (
	imageLongSide = 1568
	imagePixels   = 1_150_000
)

// shrinkImage 对图片缩放后输出一行结果："<path> <bytes> <width> <height> <new width> <new height>"。
const shrinkImage = `
import os, sys
from PIL import Image
src, dst, side, pixels = sys.argv[1], sys.argv[2], int(sys.argv[3]), int(sys.argv[4])
im = Image.open(src)
im.seek(0)
w, h = im.size
alpha = im.mode in ("RGBA", "LA", "PA") or (im.mode == "P" and "transparency" in im.info)
scale = min(1.0, side / max(w, h), (pixels / (w * h)) ** 0.5)
if scale < 1:
    im = im.resize((max(1, round(w * scale)), max(1, round(h * scale))), Image.LANCZOS)
if alpha:
    dst += ".png"
    im.convert("RGBA").save(dst, optimize=True)
else:
    dst += ".jpg"
    im.convert("RGB").save(dst, quality=85, optimize=True)
print(dst, os.path.getsize(dst), w, h, im.size[0], im.size[1])
`

func viewImage(ctx context.Context, sbx *Sandbox, full, mimeType string, size int64) (agent.Result, error) {
	if size > maxImageSource {
		return agent.Result{}, fmt.Errorf("图片太大（%s），先用 Pillow 缩小到 50 MB 以内再看", sizeText(size))
	}
	read, readType, note := full, mimeType, ""
	dst := fmt.Sprintf("/tmp/orvia-view/%d", time.Now().UnixNano())
	out, err := sbx.Run(ctx, fmt.Sprintf("mkdir -p /tmp/orvia-view && python3 -c %s %s %s %d %d", shellQuote(shrinkImage), shellQuote(full),
		shellQuote(dst), imageLongSide, imagePixels), workspace, time.Minute, nil)
	var path string
	var bytes int64
	var w, h, nw, nh int
	if err == nil && out.ExitCode == 0 {
		_, err = fmt.Sscan(strings.TrimSpace(out.Stdout), &path, &bytes, &w, &h, &nw, &nh)
	}
	switch {
	case err != nil || out.ExitCode != 0 || path == "":
		// Pillow 无法处理的图片格式（如部分特殊格式），只要原文件够小就直接传回原图。
		if size > maxImage {
			return agent.Result{}, fmt.Errorf("图片太大（%s），而且没法自动缩小，先转成 PNG 或 JPEG 再看", sizeText(size))
		}
	case nw == w && nh == h && size <= bytes && (mimeType == "image/png" || mimeType == "image/jpeg"):
		// 尺寸未超限且重编码后并未更小，直接保留清晰度更高的原图。
	default:
		read, readType = path, "image/jpeg"
		if strings.HasSuffix(path, ".png") {
			readType = "image/png"
		}
		if nw != w || nh != h {
			note = fmt.Sprintf("，原图 %d×%d，给你看的是缩小到 %d×%d 的副本；要看细节先裁出局部再看", w, h, nw, nh)
		}
	}
	data, err := sbx.ReadFile(ctx, read, maxImage)
	if read != full {
		_, _ = sbx.Run(context.WithoutCancel(ctx), "rm -f "+shellQuote(read), workspace, 10*time.Second, nil)
	}
	if err != nil {
		return agent.Result{}, friendly(err)
	}
	return agent.Result{
		Text:   fmt.Sprintf("%s（%s%s）", full, sizeText(size), note),
		Images: []agent.Image{{MimeType: readType, Data: base64.StdEncoding.EncodeToString(data)}},
	}, nil
}
