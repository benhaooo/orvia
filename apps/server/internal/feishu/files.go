package feishu

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
)

// Attachment 是飞书消息里的一个文件或图片。
type Attachment struct {
	// 图片没有文件名，这里为「图片」，下载时再起一个。
	Name string
	Resource
}

// Resource 指明从哪里下载。
type Resource struct {
	// 取值：file | image
	Kind string `json:"kind"`
	Key  string `json:"key"`
	// 带着它的那条消息。员工引用别人的文件提问时，不是员工发的这一条。
	MessageID string `json:"messageId"`
}

func attachmentOf(messageID, msgType, content string) (Attachment, bool) {
	var body struct {
		FileKey  string `json:"file_key"`
		FileName string `json:"file_name"`
		ImageKey string `json:"image_key"`
	}
	if json.Unmarshal([]byte(content), &body) != nil {
		return Attachment{}, false
	}
	switch {
	case msgType == "file" && body.FileKey != "":
		return Attachment{body.FileName, Resource{"file", body.FileKey, messageID}}, true
	case msgType == "image" && body.ImageKey != "":
		return Attachment{"图片", Resource{"image", body.ImageKey, messageID}}, true
	}
	return Attachment{}, false
}

const maxDownload = 50 << 20

// Download 下载一个附件，返回它的内容和文件名。
func (s *Service) Download(ctx context.Context, a Attachment) (name string, data []byte, err error) {
	c, err := s.Client()
	if err != nil {
		return "", nil, err
	}
	res, err := c.raw(ctx, http.MethodGet, "/open-apis/im/v1/messages/"+url.PathEscape(a.MessageID)+"/resources/"+url.PathEscape(a.Key),
		url.Values{"type": {a.Kind}}, nil, "")
	if err != nil {
		return "", nil, err
	}
	defer res.Body.Close()
	if res.StatusCode >= 300 {
		return "", nil, decode(res, nil)
	}
	data, err = io.ReadAll(io.LimitReader(res.Body, maxDownload+1))
	if err != nil {
		return "", nil, err
	}
	if len(data) > maxDownload {
		return "", nil, fmt.Errorf("文件超过 %d MB", maxDownload>>20)
	}
	// 飞书部分错误会以 HTTP 200 返回 JSON，而用户上传的 .json 附件本身也是 JSON；
	// 仅当响应无文件名且符合飞书错误结构（存在非零 code 与 msg）时才判定为错误。
	if ct := res.Header.Get("Content-Type"); strings.HasPrefix(ct, "application/json") && res.Header.Get("Content-Disposition") == "" {
		var env struct {
			Code *int   `json:"code"`
			Msg  string `json:"msg"`
		}
		if json.Unmarshal(data, &env) == nil && env.Code != nil && *env.Code != 0 {
			return "", nil, &Error{Code: *env.Code, Msg: env.Msg}
		}
	}
	name = a.Name
	if a.Kind == "image" {
		ext := ".png"
		switch http.DetectContentType(data) {
		case "image/jpeg":
			ext = ".jpg"
		case "image/gif":
			ext = ".gif"
		case "image/webp":
			ext = ".webp"
		}
		name = "图片-" + a.Key[max(len(a.Key)-6, 0):] + ext
	}
	return name, data, nil
}

func fileType(name string) string {
	switch strings.ToLower(path.Ext(name)) {
	case ".pdf":
		return "pdf"
	case ".doc", ".docx":
		return "doc"
	case ".xls", ".xlsx", ".csv":
		return "xls"
	case ".ppt", ".pptx":
		return "ppt"
	case ".mp4":
		return "mp4"
	case ".opus":
		return "opus"
	}
	return "stream"
}

func (s *Service) UploadFile(ctx context.Context, name string, data []byte) (string, error) {
	c, err := s.Client()
	if err != nil {
		return "", err
	}
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	_ = mw.WriteField("file_type", fileType(name))
	_ = mw.WriteField("file_name", name)
	fw, err := mw.CreateFormFile("file", name)
	if err != nil {
		return "", err
	}
	if _, err := fw.Write(data); err != nil {
		return "", err
	}
	if err := mw.Close(); err != nil {
		return "", err
	}
	res, err := c.raw(ctx, http.MethodPost, "/open-apis/im/v1/files", nil, &body, mw.FormDataContentType())
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	var out struct {
		Data struct {
			FileKey string `json:"file_key"`
		} `json:"data"`
	}
	if err := decode(res, &out); err != nil {
		return "", err
	}
	return out.Data.FileKey, nil
}

func FileContent(fileKey string) string {
	b, _ := json.Marshal(map[string]string{"file_key": fileKey})
	return string(b)
}

// 重试时会重新上传：上传不去重，只多出一个用不到的 file_key；发送那一步靠 uuid 去重。
func (s *Service) ReplyFile(ctx context.Context, messageID, name string, data []byte, uuid string) error {
	key, err := s.UploadFile(ctx, name, data)
	if err != nil {
		return err
	}
	_, err = s.reply(ctx, messageID, "file", FileContent(key), uuid)
	return err
}

func (s *Service) SendFile(ctx context.Context, toType, toID, name string, data []byte, uuid string) error {
	key, err := s.UploadFile(ctx, name, data)
	if err != nil {
		return err
	}
	_, err = s.Send(ctx, toType, toID, "file", FileContent(key), uuid)
	return err
}

func (c *Client) raw(ctx context.Context, method, p string, query url.Values, body io.Reader, contentType string) (*http.Response, error) {
	token, err := c.tenantToken(ctx)
	if err != nil {
		return nil, err
	}
	return c.rawAs(ctx, token, method, p, query, body, contentType)
}

func (c *Client) rawAs(ctx context.Context, token, method, p string, query url.Values, body io.Reader, contentType string) (*http.Response, error) {
	u := c.hosts.Open + p
	if len(query) > 0 {
		u += "?" + query.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, method, u, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("authorization", "Bearer "+token)
	if contentType != "" {
		req.Header.Set("content-type", contentType)
	}
	return httpClient.Do(req)
}

func (s *Service) RepliedAttachment(ctx context.Context, parentID string) (Attachment, bool, error) {
	c, err := s.Client()
	if err != nil {
		return Attachment{}, false, err
	}
	var out struct {
		Data struct {
			Items []struct {
				MessageID string `json:"message_id"`
				MsgType   string `json:"msg_type"`
				Body      struct {
					Content string `json:"content"`
				} `json:"body"`
			} `json:"items"`
		} `json:"data"`
	}
	if err := c.Do(ctx, Call{Method: http.MethodGet, Path: "/open-apis/im/v1/messages/" + url.PathEscape(parentID)}, &out); err != nil {
		return Attachment{}, false, err
	}
	if len(out.Data.Items) == 0 {
		return Attachment{}, false, nil
	}
	m := out.Data.Items[0]
	a, ok := attachmentOf(parentID, m.MsgType, m.Body.Content)
	return a, ok, nil
}

// 飞书云空间单次上传请求的体积上限。
const maxDriveUpload = 20 << 20

func (s *Service) SaveToDrive(ctx context.Context, userToken, name string, data []byte) (string, error) {
	if len(data) > maxDriveUpload {
		return "", fmt.Errorf("文件超过 %d MB，飞书一次只能上传这么大，请下载后自己上传", maxDriveUpload>>20)
	}
	c, err := s.Client()
	if err != nil {
		return "", err
	}
	var root struct {
		Data struct {
			Token string `json:"token"`
		} `json:"data"`
	}
	if err := c.Do(ctx, Call{Method: http.MethodGet, Path: "/open-apis/drive/explorer/v2/root_folder/meta", UserToken: userToken}, &root); err != nil {
		return "", err
	}
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	_ = mw.WriteField("file_name", name)
	_ = mw.WriteField("parent_type", "explorer")
	_ = mw.WriteField("parent_node", root.Data.Token)
	_ = mw.WriteField("size", strconv.Itoa(len(data)))
	fw, err := mw.CreateFormFile("file", name)
	if err != nil {
		return "", err
	}
	if _, err := fw.Write(data); err != nil {
		return "", err
	}
	if err := mw.Close(); err != nil {
		return "", err
	}
	res, err := c.rawAs(ctx, userToken, http.MethodPost, "/open-apis/drive/v1/files/upload_all", nil, &body, mw.FormDataContentType())
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	var up struct {
		Data struct {
			FileToken string `json:"file_token"`
		} `json:"data"`
	}
	if err := decode(res, &up); err != nil {
		return "", err
	}
	// 从文件元数据获取直达链接；若查询不到则兜底返回云空间首页。
	var meta struct {
		Data struct {
			Metas []struct {
				URL string `json:"url"`
			} `json:"metas"`
		} `json:"data"`
	}
	err = c.Do(ctx, Call{
		Method: http.MethodPost, Path: "/open-apis/drive/v1/metas/batch_query", UserToken: userToken,
		Body: map[string]any{"request_docs": []map[string]string{{"doc_token": up.Data.FileToken, "doc_type": "file"}}, "with_url": true},
	}, &meta)
	if err == nil && len(meta.Data.Metas) > 0 && meta.Data.Metas[0].URL != "" {
		return meta.Data.Metas[0].URL, nil
	}
	if strings.Contains(c.hosts.Open, "larksuite") {
		return "https://www.larksuite.com/drive/home/", nil
	}
	return "https://www.feishu.cn/drive/home/", nil
}
