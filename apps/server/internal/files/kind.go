package files

import (
	"path"
	"strings"
)

// PreviewKind 是文件的预览方式，对应前端 features/preview/types.ts 的 PreviewKind。
type PreviewKind string

const (
	PreviewNone     PreviewKind = "none"
	PreviewPDF      PreviewKind = "pdf"
	PreviewOffice   PreviewKind = "office"
	PreviewSheet    PreviewKind = "sheet"
	PreviewImage    PreviewKind = "image"
	PreviewMarkdown PreviewKind = "markdown"
	PreviewText     PreviewKind = "text"
)

// 超过这个大小的 xlsx 不在服务进程里解析，改在沙箱里转成 PDF：excelize 打开文件时要解压整个文件，共享字符串表也要整个读进内存。
const maxSheetFile = 10 << 20

var previewByExt = map[string]PreviewKind{
	".pdf":  PreviewPDF,
	".docx": PreviewOffice, ".doc": PreviewOffice, ".pptx": PreviewOffice, ".ppt": PreviewOffice, ".xls": PreviewOffice,
	".odt": PreviewOffice, ".odp": PreviewOffice, ".ods": PreviewOffice, ".rtf": PreviewOffice,
	".xlsx": PreviewSheet,
	".png":  PreviewImage, ".jpg": PreviewImage, ".jpeg": PreviewImage, ".gif": PreviewImage, ".webp": PreviewImage,
	".md":  PreviewMarkdown,
	".txt": PreviewText, ".csv": PreviewText, ".json": PreviewText, ".log": PreviewText, ".py": PreviewText, ".js": PreviewText,
	".ts": PreviewText, ".html": PreviewText, ".xml": PreviewText, ".yaml": PreviewText, ".yml": PreviewText, ".sql": PreviewText,
	".sh": PreviewText,
}

func PreviewOf(name string, size int64) PreviewKind {
	k, ok := previewByExt[strings.ToLower(path.Ext(name))]
	if !ok {
		return PreviewNone
	}
	if k == PreviewSheet && size > maxSheetFile {
		return PreviewOffice
	}
	return k
}
