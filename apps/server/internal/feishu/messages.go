package feishu

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
)

type messageIDResponse struct {
	Data struct {
		MessageID string `json:"message_id"`
	} `json:"data"`
}

// withUUID 给发送、回复请求带上去重键：飞书对相同 uuid 的请求 1 小时内至多成功发送一条消息（最长 50 字符），
// 但没有说明重复请求返回什么，所以调用方不能依赖重复请求返回的 message_id。uuid 为空表示不去重。
func withUUID(body map[string]string, uuid string) map[string]string {
	if uuid != "" {
		body["uuid"] = uuid
	}
	return body
}

func (s *Service) ReplyCard(ctx context.Context, messageID, card, uuid string) (string, error) {
	return s.reply(ctx, messageID, "interactive", card, uuid)
}

func (s *Service) reply(ctx context.Context, messageID, msgType, content, uuid string) (string, error) {
	c, err := s.Client()
	if err != nil {
		return "", err
	}
	var out messageIDResponse
	err = c.Do(ctx, Call{
		Method: http.MethodPost, Path: "/open-apis/im/v1/messages/" + url.PathEscape(messageID) + "/reply",
		Body: withUUID(map[string]string{"msg_type": msgType, "content": content}, uuid),
	}, &out)
	return out.Data.MessageID, err
}

func (s *Service) Send(ctx context.Context, toType, toID, msgType, content, uuid string) (string, error) {
	c, err := s.Client()
	if err != nil {
		return "", err
	}
	var out messageIDResponse
	err = c.Do(ctx, Call{
		Method: http.MethodPost, Path: "/open-apis/im/v1/messages", Query: url.Values{"receive_id_type": {toType}},
		Body: withUUID(map[string]string{"receive_id": toID, "msg_type": msgType, "content": content}, uuid),
	}, &out)
	return out.Data.MessageID, err
}

func (s *Service) SendText(ctx context.Context, toType, toID, text string) (string, error) {
	content, _ := json.Marshal(map[string]string{"text": text})
	return s.Send(ctx, toType, toID, "text", string(content), "")
}

func (s *Service) PatchCard(ctx context.Context, messageID, card string) error {
	c, err := s.Client()
	if err != nil {
		return err
	}
	return c.Do(ctx, Call{Method: http.MethodPatch, Path: "/open-apis/im/v1/messages/" + url.PathEscape(messageID), Body: map[string]string{"content": card}}, nil)
}

// 为指定消息添加表情回复（如 "OK"），需要 im:message.reactions:write_only 权限。
func (s *Service) React(ctx context.Context, messageID, emoji string) error {
	c, err := s.Client()
	if err != nil {
		return err
	}
	return c.Do(ctx, Call{
		Method: http.MethodPost, Path: "/open-apis/im/v1/messages/" + url.PathEscape(messageID) + "/reactions",
		Body: map[string]any{"reaction_type": map[string]string{"emoji_type": emoji}},
	}, nil)
}
