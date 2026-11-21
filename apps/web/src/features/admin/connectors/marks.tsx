import { useState, type ReactNode } from "react";
import { siAtlassian, siGithub, siLinear, siNotion, siSentry } from "simple-icons";
import { cx } from "@/ui";

/**
 * Connector tiles. Well-known services show their own logo (Simple Icons, CC0) the way their app icon looks; our own
 * systems get a line drawing in the app's style. The admin can link a picture instead.
 */

/** The soft gradient the platform marks use. */
const tint = (hue: number, sat = 70, light = 60) =>
  `linear-gradient(145deg, hsl(${hue} ${sat}% ${light}%), hsl(${(hue + 14) % 360} ${sat - 6}% ${light - 14}%))`;

interface Mark {
  bg: string;
  fg?: string;
  /** A filled logo (24×24). */
  logo?: string;
  /** Or a line drawing (24×24). */
  glyph?: ReactNode;
}

/** Well-known services, as their app icons look. */
const BRANDS: Record<string, Mark> = {
  notion: { bg: "#ffffff", fg: "#000000", logo: siNotion.path },
  linear: { bg: `#${siLinear.hex}`, logo: siLinear.path },
  atlassian: { bg: `#${siAtlassian.hex}`, logo: siAtlassian.path },
  sentry: { bg: `#${siSentry.hex}`, logo: siSentry.path },
  github: { bg: `#${siGithub.hex}`, logo: siGithub.path },
  // Not in Simple Icons: AMap's white navigation arrow on its blue.
  amap: { bg: "linear-gradient(145deg, #3aa0ff, #1a6dff)", logo: "M3.5 10.6 20.5 3.5 13.4 20.5l-2.3-7.6z" },
};

/** Our own systems: a server rack; anything else: two blocks joined. */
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

/** The tile a template gets: its brand's, our server for 自建服务, blocks otherwise. */
function markOf(template?: string | null): Mark {
  if (template && BRANDS[template]) return BRANDS[template];
  if (template === "custom") return { bg: tint(222), glyph: SERVER };
  return { bg: tint(192), glyph: BLOCKS };
}

/** A connector's tile: the picture the admin linked, else its template's mark (also when the picture won't load). */
export function ConnectorMark({
  template,
  iconUrl,
  muted,
  size = "h-11 w-11 rounded-[14px]",
}: {
  template?: string | null;
  iconUrl?: string | null;
  muted?: boolean;
  /** Width, height and corner radius. */
  size?: string;
}) {
  const [broken, setBroken] = useState<string | null>(null);
  if (iconUrl && broken !== iconUrl)
    return (
      <span className={cx("grid shrink-0 place-items-center overflow-hidden bg-panel shadow-[inset_0_0_0_1px_rgb(128_128_128/0.2)]", size, muted && "opacity-50 grayscale")}>
        <img src={iconUrl} alt="" referrerPolicy="no-referrer" className="h-full w-full object-cover" onError={() => setBroken(iconUrl)} />
      </span>
    );
  const m = markOf(template);
  return (
    <span
      className={cx("grid shrink-0 place-items-center", size, muted ? "bg-sunken text-faint" : "shadow-[inset_0_0_0_1px_rgb(128_128_128/0.2)]")}
      style={muted ? undefined : { background: m.bg, color: m.fg ?? "#fff" }}
    >
      {m.logo ? (
        <svg viewBox="0 0 24 24" className="h-[52%] w-[52%]" fill="currentColor" aria-hidden>
          <path d={m.logo} />
        </svg>
      ) : (
        <svg viewBox="0 0 24 24" className="h-[54%] w-[54%]" fill="none" stroke="currentColor" strokeWidth="1.9" strokeLinecap="round" strokeLinejoin="round" aria-hidden>
          {m.glyph}
        </svg>
      )}
    </span>
  );
}
