package files

import "context"

// Converter 把 Office 文件转成 PDF，由 sandbox 实现（在一次性沙箱里用 LibreOffice）。
// 文件本身转不了时返回 ErrCannotPreview，沙箱名额满时返回 ErrBusy，沙箱没有启用时返回 ErrNoConverter。
type Converter interface {
	CanConvert(ctx context.Context, tenantID string) (bool, error)
	ConvertToPDF(ctx context.Context, tenantID, name string, data []byte) ([]byte, error)
}

type office struct{ conv Converter }

func (o office) ready(ctx context.Context, tenantID string) error {
	if o.conv == nil {
		return ErrNoConverter
	}
	ok, err := o.conv.CanConvert(ctx, tenantID)
	if err != nil {
		return err
	}
	if !ok {
		return ErrNoConverter
	}
	return nil
}

func (o office) produce(ctx context.Context, tenantID string, f source) (PreviewContent, error) {
	if o.conv == nil {
		return PreviewContent{}, ErrNoConverter
	}
	pdf, err := o.conv.ConvertToPDF(ctx, tenantID, f.Name, f.Content)
	if err != nil {
		return PreviewContent{}, err
	}
	return PreviewContent{Type: "application/pdf", Body: pdf}, nil
}
