package feishu

import (
	"fmt"
	"html"
	"net/http"
	"net/url"
	"strings"
)

var pageIcons = map[string]string{
	"success": `<path d="M6.5 12.5l3.6 3.6L17.5 8.7" />`,
	"info":    `<path d="M12 7.2v.01M12 11v6" />`,
	"error":   `<path d="M8 8l8 8M16 8l-8 8" />`,
}

// AuthorizedText 是授权成功页面的文字。resumed 表示有对话正在等这次授权，智能体已经接着回答。
func AuthorizedText(system string, resumed bool) string {
	if resumed {
		return "已授权「" + system + "」。智能体会接着回答刚才的问题，这个页面可以关掉。"
	}
	return "已授权「" + system + "」。可以回到对话里继续了，这个页面可以关掉。"
}

// 渲染状态结果页；status 可选 success / info / error，传入非 nil 的 bot 时会附加「回到飞书对话」按钮。
func RenderPage(w http.ResponseWriter, httpStatus int, status, title, text string, bot *App) {
	back := `<button class="btn ghost" type="button" onclick="window.close()">关闭页面</button>`
	if bot != nil {
		link := fmt.Sprintf("https://%s/client/bot/open?appId=%s", HostsFor(bot.Edition).Applink, url.QueryEscape(bot.AppID))
		back = fmt.Sprintf(`<a class="btn primary" href="%s">回到飞书对话</a>
       %s`, html.EscapeString(link), back)
	}
	page := strings.NewReplacer(
		"{{TITLE}}", html.EscapeString(title),
		"{{TEXT}}", html.EscapeString(text),
		"{{STATUS}}", status,
		"{{ICON}}", pageIcons[status],
		"{{BACK}}", back,
	).Replace(pageTemplate)
	w.Header().Set("content-type", "text/html; charset=utf-8")
	w.WriteHeader(httpStatus)
	_, _ = w.Write([]byte(page))
}

const pageTemplate = `<!doctype html>
<html lang="zh-CN">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1,viewport-fit=cover">
<title>{{TITLE}} · Orvia</title>
<style>
  :root {
    --bg: #f4f5f8; --card: #ffffff; --fg: #15171c; --muted: #5f6573; --faint: #9aa0ab; --line: #e7e9ee;
    --accent: #3d5afe; --accent-fg: #fff; --accent-soft: #eef1ff;
    --success: #16a34a; --success-soft: #e8f7ee; --info: #3d5afe; --info-soft: #eef1ff; --error: #dc2626; --error-soft: #fdecec;
    color-scheme: light;
  }
  @media (prefers-color-scheme: dark) {
    :root {
      --bg: #0e1014; --card: #171a20; --fg: #eceef2; --muted: #a3a9b5; --faint: #6c7280; --line: #262a33;
      --accent: #6d84ff; --accent-fg: #fff; --accent-soft: #1d2340;
      --success: #34d27a; --success-soft: #12271c; --info: #6d84ff; --info-soft: #1d2340; --error: #f87171; --error-soft: #2c1617;
      color-scheme: dark;
    }
  }
  * { box-sizing: border-box; }
  html, body { margin: 0; height: 100%; }
  body {
    font: 15px/1.6 -apple-system, BlinkMacSystemFont, "PingFang SC", "Hiragino Sans GB", "Microsoft YaHei", sans-serif;
    background: var(--bg); color: var(--fg); -webkit-font-smoothing: antialiased;
    display: flex; flex-direction: column; align-items: center; justify-content: center;
    padding: 24px 16px calc(24px + env(safe-area-inset-bottom));
    background-image: radial-gradient(60rem 30rem at 50% -10%, var(--accent-soft), transparent 70%);
  }
  .brand { display: flex; align-items: center; gap: 8px; font-weight: 600; font-size: 15px; letter-spacing: .01em; margin-bottom: 20px; color: var(--fg); }
  .brand svg { width: 26px; height: 26px; }
  .card {
    width: 100%; max-width: 380px; background: var(--card); border: 1px solid var(--line); border-radius: 18px;
    padding: 36px 28px 28px; text-align: center;
    box-shadow: 0 1px 2px rgba(16,24,40,.04), 0 12px 32px -12px rgba(16,24,40,.12);
    animation: rise .35s ease-out both;
  }
  .mark {
    width: 72px; height: 72px; margin: 0 auto 22px; border-radius: 50%;
    display: grid; place-items: center; background: var(--{{STATUS}}-soft); color: var(--{{STATUS}});
    box-shadow: 0 0 0 8px color-mix(in srgb, var(--{{STATUS}}-soft) 45%, transparent);
    animation: pop .4s .1s cubic-bezier(.2,1.4,.4,1) both;
  }
  .mark svg { width: 38px; height: 38px; fill: none; stroke: currentColor; stroke-width: 2.6; stroke-linecap: round; stroke-linejoin: round; }
  h1 { font-size: 21px; line-height: 1.3; margin: 0 0 8px; font-weight: 650; }
  p { margin: 0; color: var(--muted); }
  .actions { display: grid; gap: 10px; margin-top: 28px; }
  .btn {
    display: block; width: 100%; padding: 11px 16px; border-radius: 11px; font: inherit; font-weight: 550;
    text-decoration: none; cursor: pointer; border: 1px solid transparent; transition: filter .15s, background .15s;
  }
  .btn.primary { background: var(--accent); color: var(--accent-fg); }
  .btn.primary:hover { filter: brightness(1.06); }
  .btn.ghost { background: transparent; color: var(--muted); border-color: var(--line); }
  .btn.ghost:hover { background: var(--bg); }
  footer { margin-top: 24px; font-size: 12px; color: var(--faint); }
  @keyframes rise { from { opacity: 0; transform: translateY(8px); } }
  @keyframes pop { from { opacity: 0; transform: scale(.6); } }
  @media (prefers-reduced-motion: reduce) { .card, .mark { animation: none; } }
</style>
</head>
<body>
  <div class="brand">
    <svg viewBox="0 0 32 32" aria-hidden="true"><rect width="32" height="32" rx="9" fill="var(--accent)"/><circle cx="16" cy="16" r="7.5" fill="none" stroke="#fff" stroke-width="3"/><circle cx="21.5" cy="10.5" r="2.6" fill="#fff"/></svg>
    Orvia
  </div>
  <main class="card">
    <div class="mark" aria-hidden="true"><svg viewBox="0 0 24 24">{{ICON}}</svg></div>
    <h1>{{TITLE}}</h1>
    <p>{{TEXT}}</p>
    <div class="actions">{{BACK}}</div>
  </main>
  <footer>Orvia · 企业智能助手</footer>
</body>
</html>`
