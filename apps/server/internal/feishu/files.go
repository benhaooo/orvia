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
	"strings"
)

// Attachment is a file or picture an employee sent the bot.
type Attachment struct {
	// file | image
	Kind string `json:"kind"`
	Key  string `json:"key"`
	Name string `json:"name,omitempty"`
	// MessageID: the message that carries it, when it is not the one being answered (a file replied to).
	MessageID string `json:"messageId,omitempty"`
}

// attachmentOf reads a file or image message.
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

// maxDownload bounds an attachment.
const maxDownload = 50 << 20

// Download fetches an attachment of a message the bot received. Pictures get a name from their type.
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
	// Feishu reports some errors as JSON with status 200; an attached .json file is JSON too. Only Feishu's error
	// shape (a non-zero code with a msg, and no file name sent) is an error.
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

// fileType is the upload type Feishu wants for a file name.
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

// UploadFile uploads a file for a file message; returns its file_key.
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
	fw.Write(data)
	mw.Close()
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

// FileContent is the content of a file message.
func FileContent(fileKey string) string {
	b, _ := json.Marshal(map[string]string{"file_key": fileKey})
	return string(b)
}

// ReplyFile replies to a message with a file.
func (s *Service) ReplyFile(ctx context.Context, appID, messageID, name string, data []byte) error {
	key, err := s.UploadFile(ctx, appID, name, data)
	if err != nil {
		return err
	}
	c, err := s.Client(appID)
	if err != nil {
		return err
	}
	return c.Do(ctx, Call{Method: http.MethodPost, Path: "/open-apis/im/v1/messages/" + url.PathEscape(messageID) + "/reply",
		Body: map[string]string{"msg_type": "file", "content": FileContent(key)}}, nil)
}

// SendFile sends a file to a chat (chat_id) or a person (open_id).
func (s *Service) SendFile(ctx context.Context, appID, toType, toID, name string, data []byte) error {
	key, err := s.UploadFile(ctx, appID, name, data)
	if err != nil {
		return err
	}
	_, err = s.Send(ctx, appID, toType, toID, "file", FileContent(key))
	return err
}

// raw sends a request as the app and returns the response as it is (binary downloads, multipart uploads).
func (c *Client) raw(ctx context.Context, method, p string, query url.Values, body io.Reader, contentType string) (*http.Response, error) {
	token, err := c.tenantToken(ctx)
	if err != nil {
		return nil, err
	}
	return c.rawAs(ctx, token, method, p, query, body, contentType)
}

// rawAs is raw with a given token (an employee's).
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

// RepliedAttachment is the file or picture in the message that messageID replies to, if it has one.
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

// maxDriveUpload is the most Feishu takes in one upload request.
const maxDriveUpload = 20 << 20

// DriveScopes are the employee scopes saving to their cloud drive needs.
var DriveScopes = []string{"drive:file:upload", "drive:drive.metadata:readonly"}

// SaveToDrive uploads a file into the root of the employee's own cloud drive (我的空间), as the employee, and returns
// a link to open it.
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
	_ = mw.WriteField("size", fmt.Sprint(len(data)))
	fw, err := mw.CreateFormFile("file", name)
	if err != nil {
		return "", err
	}
	fw.Write(data)
	mw.Close()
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
	// The link comes from the file's metadata; without it the drive home is the next best place.
	var meta struct {
		Data struct {
			Metas []struct {
				URL string `json:"url"`
			} `json:"metas"`
		} `json:"data"`
	}
	err = c.Do(ctx, Call{Method: http.MethodPost, Path: "/open-apis/drive/v1/metas/batch_query", UserToken: userToken,
		Body: map[string]any{"request_docs": []map[string]string{{"doc_token": up.Data.FileToken, "doc_type": "file"}}, "with_url": true}}, &meta)
	if err == nil && len(meta.Data.Metas) > 0 && meta.Data.Metas[0].URL != "" {
		return meta.Data.Metas[0].URL, nil
	}
	if strings.Contains(c.hosts.Open, "larksuite") {
		return "https://www.larksuite.com/drive/home/", nil
	}
	return "https://www.feishu.cn/drive/home/", nil
}
