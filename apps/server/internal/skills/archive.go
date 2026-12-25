package skills

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"errors"
	"io"
	"path"
	"regexp"
	"sort"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"orvia/internal/platform/apperr"
)

func cleanPath(p string) (string, bool) {
	p = strings.TrimPrefix(path.Clean("/"+strings.ReplaceAll(p, "\\", "/")), "/")
	if p == "" || p == "." || strings.HasPrefix(p, "../") {
		return "", false
	}
	return p, true
}

func findSkills(files map[string][]byte, under, only string) ([]Found, error) {
	var dirs []string
	for name := range files {
		if path.Base(name) == "SKILL.md" {
			dirs = append(dirs, path.Dir(name))
		}
	}
	sort.Strings(dirs)
	var out []Found
	seen := map[string]bool{}
	for _, dir := range dirs {
		if dir == "." {
			dir = ""
		}
		if under != "" && dir != under && !strings.HasPrefix(dir, under+"/") {
			continue
		}
		meta := frontMatter(files[path.Join(dir, "SKILL.md")])
		name := skillName(meta.Name, dir, under)
		if name == "" || seen[name] || (only != "" && name != only && path.Base(dir) != only) {
			continue
		}
		archive, n, size, err := tarDir(files, dir)
		if err != nil {
			return nil, err
		}
		if size > maxSkillSize {
			return nil, apperr.Invalidf("技能「%s」超过 %d MB", name, maxSkillSize>>20)
		}
		seen[name] = true
		lic := licenseOf(meta.License, files, dir)
		out = append(out, Found{Name: name, Description: meta.Description, License: lic, Path: dir, Files: n, Size: size, archive: archive})
	}
	if len(out) == 0 {
		return nil, apperr.Invalidf("没有找到技能：技能是一个带 SKILL.md 的文件夹")
	}
	if len(out) > maxSkills {
		return nil, apperr.Invalidf("一次找到 %d 个技能，太多了：请指定仓库里的某个文件夹", len(out))
	}
	return out, nil
}

var licenseFiles = []string{"LICENSE", "LICENSE.txt", "LICENSE.md", "LICENCE", "LICENCE.txt", "COPYING"}

// licenseOf 识别技能的开源协议。SKILL.md 常只写“见 LICENSE.txt”或留空，此时依次读取技能目录和仓库根目录下的协议文件识别 SPDX 标识。
func licenseOf(declared string, files map[string][]byte, dir string) string {
	low := strings.ToLower(declared)
	if declared != "" && !strings.Contains(low, "license.") && !strings.Contains(low, "licence.") &&
		!strings.Contains(low, "license file") && !strings.Contains(low, "complete terms") {
		return declared
	}
	for _, d := range []string{dir, ""} {
		for _, f := range licenseFiles {
			data, ok := files[path.Join(d, f)]
			if !ok {
				continue
			}
			if id := spdxOf(data); id != "" {
				return id
			}
			// 无法识别出具体协议类型时（通常是自定义商业条款），保留 SKILL.md 原声明。
			if declared == "" {
				return "见 " + f
			}
			return declared
		}
		if d == "" {
			break
		}
	}
	return declared
}

func spdxOf(data []byte) string {
	head := strings.ToLower(string(data[:min(len(data), 2000)]))
	switch {
	case strings.Contains(head, "apache license") && strings.Contains(head, "version 2.0"):
		return "Apache-2.0"
	case strings.Contains(head, "mit license") || strings.Contains(head, "permission is hereby granted, free of charge"):
		return "MIT"
	case strings.Contains(head, "isc license"):
		return "ISC"
	case strings.Contains(head, "mozilla public license"):
		return "MPL-2.0"
	case strings.Contains(head, "this is free and unencumbered software"):
		return "Unlicense"
	case strings.Contains(head, "creative commons attribution 4.0"):
		return "CC-BY-4.0"
	case strings.Contains(head, "redistribution and use in source and binary forms"):
		return "BSD"
	case strings.Contains(head, "gnu affero general public license"):
		return "AGPL"
	case strings.Contains(head, "gnu general public license"):
		return "GPL"
	}
	return ""
}

type skillMeta struct {
	Name        string `yaml:"name"`
	Description string `yaml:"description"`
	License     string `yaml:"license"`
}

func frontMatter(md []byte) skillMeta {
	var m skillMeta
	text := strings.ReplaceAll(string(md), "\r\n", "\n")
	rest, ok := strings.CutPrefix(text, "---\n")
	if !ok {
		return m
	}
	head, _, ok := strings.Cut(rest, "\n---")
	if !ok {
		return m
	}
	if yaml.Unmarshal([]byte(head), &m) != nil {
		// 部分技能的 description 里包含未加引号的 "key: value" 导致 YAML 解析失败，降级为按行简单解析。
		for line := range strings.SplitSeq(head, "\n") {
			k, v, _ := strings.Cut(line, ":")
			v = strings.Trim(strings.TrimSpace(v), `"'`)
			switch strings.TrimSpace(k) {
			case "name":
				m.Name = v
			case "description":
				m.Description = v
			case "license":
				m.License = v
			}
		}
	}
	m.Description = strings.Join(strings.Fields(m.Description), " ")
	m.License = strings.TrimSpace(m.License)
	return m
}

var nameChars = regexp.MustCompile(`[^a-z0-9._-]+`)

func skillName(declared, dir, under string) string {
	n := strings.ToLower(strings.TrimSpace(declared))
	if n == "" {
		n = strings.ToLower(path.Base(dir))
		if dir == "" || dir == under {
			n = strings.ToLower(path.Base(under))
		}
	}
	n = strings.Trim(nameChars.ReplaceAllString(strings.ReplaceAll(n, " ", "-"), "-"), "-.")
	if len(n) > 64 {
		n = n[:64]
	}
	return n
}

func tarDir(files map[string][]byte, dir string) ([]byte, int, int, error) {
	var names []string
	for name := range files {
		if dir == "" || strings.HasPrefix(name, dir+"/") {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	size := 0
	for _, name := range names {
		rel := strings.TrimPrefix(strings.TrimPrefix(name, dir), "/")
		data := files[name]
		mode := int64(0o644)
		if strings.HasSuffix(rel, ".sh") || strings.HasSuffix(rel, ".py") {
			mode = 0o755
		}
		if err := tw.WriteHeader(&tar.Header{Name: rel, Mode: mode, Size: int64(len(data)), ModTime: time.Unix(0, 0)}); err != nil {
			return nil, 0, 0, err
		}
		if _, err := tw.Write(data); err != nil {
			return nil, 0, 0, err
		}
		size += len(data)
	}
	if err := tw.Close(); err != nil {
		return nil, 0, 0, err
	}
	if err := gz.Close(); err != nil {
		return nil, 0, 0, err
	}
	return buf.Bytes(), len(names), size, nil
}

// unpack 依次读出技能压缩包（skills.archive，由 tarDir 打包）里的每个文件。
func unpack(archive []byte, each func(name string, mode int64, data []byte) error) error {
	zr, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		return err
	}
	tr := tar.NewReader(zr)
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		name, ok := cleanPath(h.Name)
		if !ok || h.Typeflag != tar.TypeReg {
			continue
		}
		data, err := io.ReadAll(tr)
		if err != nil {
			return err
		}
		if err := each(name, h.Mode, data); err != nil {
			return err
		}
	}
}

// Bundle 把多个技能合成一个 tar.gz，每个技能在以自己名字命名的文件夹里。
func Bundle(list []Usable) ([]byte, error) {
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, sk := range list {
		err := unpack(sk.archive, func(name string, mode int64, data []byte) error {
			if err := tw.WriteHeader(&tar.Header{Name: sk.Name + "/" + name, Mode: mode&0o755 | 0o644, Size: int64(len(data)), ModTime: time.Unix(0, 0)}); err != nil {
				return err
			}
			_, err := tw.Write(data)
			return err
		})
		if err != nil {
			return nil, err
		}
	}
	if err := tw.Close(); err != nil {
		return nil, err
	}
	if err := gz.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
