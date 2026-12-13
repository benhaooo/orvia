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

type Attachment struct {
	// 取值：file | image
	Kind string `json:"kind"`
	Key  string `json:"key"`
	Name string `json:"name,omitempty"`
	// 当附件来自被引用的消息而非当前回复的这条消息时，记录实际携带该附件的 message_id。
	MessageID string `json:"messageId,omitempty"`
}

func attachmentOf(msgType, content string) (Attachment, bool) {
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
		return Attachment{Kind: "file", Key: body.FileKey, Name: body.FileName}, true
	case msgType == "image" && body.ImageKey != "":
		return Attachment{Kind: "image", Key: body.ImageKey}, true
	}
	return Attachment{}, false
}

const maxDownload = 50 << 20

func (s *Service) Download(ctx context.Context, appID, messageID string, a Attachment) (name string, data []byte, err error) {
	c, err := s.Client(appID)
	if err != nil {
		return "", nil, err
	}
	if a.MessageID != "" {
		messageID = a.MessageID
	}
	res, err := c.raw(ctx, http.MethodGet, "/open-apis/im/v1/messages/"+url.PathEscape(messageID)+"/resources/"+url.PathEscape(a.Key),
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
	if name == "" {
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

func (s *Service) UploadFile(ctx context.Context, appID, name string, data []byte) (string, error) {
	c, err := s.Client(appID)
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

func (s *Service) ReplyFile(ctx context.Context, appID, messageID, name string, data []byte) error {
	key, err := s.UploadFile(ctx, appID, name, data)
	if err != nil {
		return err
	}
	c, err := s.Client(appID)
	if err != nil {
		return err
	}
	return c.Do(ctx, Call{
		Method: http.MethodPost, Path: "/open-apis/im/v1/messages/" + url.PathEscape(messageID) + "/reply",
		Body: map[string]string{"msg_type": "file", "content": FileContent(key)},
	}, nil)
}

func (s *Service) SendFile(ctx context.Context, appID, toType, toID, name string, data []byte) error {
	key, err := s.UploadFile(ctx, appID, name, data)
	if err != nil {
		return err
	}
	_, err = s.Send(ctx, appID, toType, toID, "file", FileContent(key))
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

func (s *Service) RepliedAttachment(ctx context.Context, appID, parentID string) (Attachment, bool, error) {
	c, err := s.Client(appID)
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
	a, ok := attachmentOf(m.MsgType, m.Body.Content)
	a.MessageID = parentID
	return a, ok, nil
}

// 飞书云空间单次上传请求的体积上限。
const maxDriveUpload = 20 << 20

var DriveScopes = []string{"drive:file:upload", "drive:drive.metadata:readonly"}

func (s *Service) SaveToDrive(ctx context.Context, appID, userToken, name string, data []byte) (string, error) {
	if len(data) > maxDriveUpload {
		return "", fmt.Errorf("文件超过 %d MB，飞书一次只能上传这么大，请下载后自己上传", maxDriveUpload>>20)
	}
	c, err := s.Client(appID)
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
