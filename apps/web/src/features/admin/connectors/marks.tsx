import { useState, type ReactNode } from "react";
import { siAtlassian, siGithub, siLinear, siNotion, siSentry } from "simple-icons";

import { FEISHU_BLUE, FeishuGlyph } from "@/features/auth";
import { cx } from "@/ui";

/**
 * 连接器图标块：常见服务使用 Simple Icons（CC0）品牌标志，自研/通用连接器使用应用风格的线性图标；管理员也可自定义图标链接。
 */

const tint = (hue: number, sat = 70, light = 60) =>
  `linear-gradient(145deg, hsl(${hue} ${sat}% ${light}%), hsl(${(hue + 14) % 360} ${sat - 6}% ${light - 14}%))`;

interface Mark {
  bg: string;
  fg?: string;
  logo?: string;
  glyph?: ReactNode;
  /** 自带独立 viewBox 的矢量图标，按原样渲染。 */
  art?: { viewBox: string; node: ReactNode };
}

const BRANDS: Record<string, Mark> = {
  notion: { bg: "#ffffff", fg: "#000000", logo: siNotion.path },
  linear: { bg: `#${siLinear.hex}`, logo: siLinear.path },
  atlassian: { bg: `#${siAtlassian.hex}`, logo: siAtlassian.path },
  sentry: { bg: `#${siSentry.hex}`, logo: siSentry.path },
  github: { bg: `#${siGithub.hex}`, logo: siGithub.path },
  // Simple Icons 未收录高德地图，手绘蓝底白色导航箭头。
  amap: {
    bg: "linear-gradient(145deg, #3aa0ff, #1a6dff)",
    logo: "M3.5 10.6 20.5 3.5 13.4 20.5l-2.3-7.6z",
  },
  // 飞书内置工具包图标。
  feishu: { bg: "#ffffff", fg: FEISHU_BLUE, art: { viewBox: "0 0 48 48", node: <FeishuGlyph /> } },
};

const SERVER = (
  <>
    <rect x="4" y="4" width="16" height="6.5" rx="2" />
    <rect x="4" y="13.5" width="16" height="6.5" rx="2" />
    <path d="M7.75 7.25h.01M7.75 16.75h.01" strokeWidth="2.6" />
    <path d="M11.5 7.25h5M11.5 16.75h5" />
  </>
);

const BLOCKS = (
  <>
    <rect x="3.5" y="8.5" width="7" height="7" rx="2" />
    <rect x="13.5" y="8.5" width="7" height="7" rx="2" />
    <path d="M10.5 12h3" />
  </>
);

function markOf(template?: string | null): Mark {
  if (template && BRANDS[template]) return BRANDS[template];
  if (template === "custom") return { bg: tint(222), glyph: SERVER };
  return { bg: tint(192), glyph: BLOCKS };
}

export function ConnectorMark({
  template,
  iconUrl,
  muted,
  size = "h-11 w-11 rounded-[14px]",
}: {
  template?: string | null;
  iconUrl?: string | null;
  muted?: boolean;
  size?: string;
}) {
  const [broken, setBroken] = useState<string | null>(null);
  if (iconUrl && broken !== iconUrl)
    return (
      <span
        className={cx(
          "grid shrink-0 place-items-center overflow-hidden bg-panel shadow-[inset_0_0_0_1px_rgb(128_128_128/0.2)]",
          size,
          muted && "opacity-50 grayscale",
        )}
      >
        <img
          src={iconUrl}
          alt=""
          referrerPolicy="no-referrer"
          className="h-full w-full object-cover"
          onError={() => setBroken(iconUrl)}
        />
      </span>
    );
  const m = markOf(template);
  return (
    <span
      className={cx(
        "grid shrink-0 place-items-center",
        size,
        muted ? "bg-sunken text-faint" : "shadow-[inset_0_0_0_1px_rgb(128_128_128/0.2)]",
      )}
      style={muted ? undefined : { background: m.bg, color: m.fg ?? "#fff" }}
    >
      {m.art ? (
        <svg viewBox={m.art.viewBox} className="h-[56%] w-[56%]" aria-hidden>
          {m.art.node}
        </svg>
      ) : m.logo ? (
        <svg viewBox="0 0 24 24" className="h-[52%] w-[52%]" fill="currentColor" aria-hidden>
          <path d={m.logo} />
        </svg>
      ) : (
        <svg
          viewBox="0 0 24 24"
          className="h-[54%] w-[54%]"
          fill="none"
          stroke="currentColor"
          strokeWidth="1.9"
          strokeLinecap="round"
          strokeLinejoin="round"
          aria-hidden
        >
          {m.glyph}
        </svg>
      )}
    </span>
  );
}
