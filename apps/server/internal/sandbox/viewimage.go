package sandbox

import (
	"context"
	"encoding/base64"
	"fmt"
	"strings"
	"time"

	"orvia/internal/agent"
)

// Pictures are shrunk in the sandbox before the model sees them: providers scale anything larger down anyway, so
// the extra pixels only make requests bigger. The long side stays within 1568 px and the area within about
// 1.15 megapixels; pictures without transparency become JPEG. The file itself is left as it is.
const (
	imageLongSide = 1568
	imagePixels   = 1_150_000
)

// shrinkImage prints "<path> <bytes> <width> <height> <new width> <new height>" for the shrunk copy.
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
		// Not a picture Pillow reads: hand over the file as it is when it is small enough.
		if size > maxImage {
			return agent.Result{}, fmt.Errorf("图片太大（%s），而且没法自动缩小，先转成 PNG 或 JPEG 再看", sizeText(size))
		}
	case nw == w && nh == h && size <= bytes && (mimeType == "image/png" || mimeType == "image/jpeg"):
		// Already small: the original is the better copy.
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
	return agent.Result{Text: fmt.Sprintf("%s（%s%s）", full, sizeText(size), note),
		Images: []agent.Image{{MimeType: readType, Data: base64.StdEncoding.EncodeToString(data)}}}, nil
}
