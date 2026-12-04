// The app's icons. Everything comes from Lucide (https://lucide.dev), renamed to what it means here and drawn with
// one stroke width and default size; the Orvia mark and the spinner are our own. Code uses these names, never
// lucide-react directly, so the set can be restyled or swapped in this one file.

import * as L from "lucide-react";

type P = { className?: string };

const STROKE = 1.75;

function icon(Icon: L.LucideIcon) {
  const C = ({ className = "h-4 w-4" }: P) => <Icon className={className} strokeWidth={STROKE} aria-hidden />;
  C.displayName = Icon.displayName;
  return C;
}

// Actions
export const Plus = icon(L.Plus);
export const Compose = icon(L.SquarePen);
export const Trash = icon(L.Trash2);
export const Copy = icon(L.Copy);
export const Check = icon(L.Check);
export const X = icon(L.X);
export const Search = icon(L.Search);
export const External = icon(L.ExternalLink);
export const Logout = icon(L.LogOut);
export const Expand = icon(L.Maximize);
export const Shrink = icon(L.Minimize);
export const Play = icon(L.Play);
export const Pause = icon(L.Pause);
export const Stop = icon(L.Square);
export const More = icon(L.Ellipsis);
export const Pencil = icon(L.PenLine);
export const Refresh = icon(L.RefreshCw);

// Navigation
export const ArrowLeft = icon(L.ArrowLeft);
export const ArrowUp = icon(L.ArrowUp);
export const Chevron = icon(L.ChevronRight);
export const ChevronDown = icon(L.ChevronDown);
export const PanelLeft = icon(L.PanelLeft);
export const PanelRight = icon(L.PanelRight);

// Things
export const Message = icon(L.MessageCircle);
export const Users = icon(L.Users);
export const Doc = icon(L.FileText);
export const Folder = icon(L.Folder);
export const Download = icon(L.Download);
export const Paperclip = icon(L.Paperclip);
export const FileSlides = icon(L.Presentation);
export const FileSheet = icon(L.FileSpreadsheet);
export const FileImage = icon(L.FileImage);
export const FileAny = icon(L.File);
export const Eye = icon(L.Eye);
export const CloudUp = icon(L.CloudUpload);
export const Upload = icon(L.Upload);
export const Clock = icon(L.Clock);
export const Monitor = icon(L.Monitor);
export const Cpu = icon(L.Cpu);
export const Book = icon(L.BookOpen);
export const Globe = icon(L.Globe);
export const Database = icon(L.Database);
export const Terminal = icon(L.SquareTerminal);
export const Mail = icon(L.Mail);
export const Plug = icon(L.Plug);
export const Blocks = icon(L.Blocks);
export const Key = icon(L.KeyRound);
export const FilePdf = icon(L.FileType);
export const Image = icon(L.Image);
export const Palette = icon(L.Palette);
export const Pen = icon(L.PenLine);
export const Code = icon(L.Code);
export const Calendar = icon(L.Calendar);
export const Translate = icon(L.Languages);
export const Sparkles = icon(L.Sparkles);

// Admin sections
export const Chart = icon(L.ChartColumn);
export const Orbit = icon(L.Orbit);
export const Bot = icon(L.Bot);
export const Shield = icon(L.ShieldCheck);
export const Gear = icon(L.Settings);

/** The Orvia mark on an accent tile. */
export const Logo = ({ className }: P) => (
  <svg className={className} viewBox="0 0 32 32">
    <rect width="32" height="32" rx="9" fill="var(--accent)" />
    <circle cx="16" cy="16" r="7.5" fill="none" stroke="white" strokeWidth="3" />
    <circle cx="21.5" cy="10.5" r="2.6" fill="white" />
  </svg>
);

/** Loading: a faint ring with a turning arc. */
export const Spinner = ({ className = "h-4 w-4" }: P) => (
  <svg className={`${className} animate-spin`} viewBox="0 0 24 24" fill="none" aria-hidden>
    <circle cx="12" cy="12" r="9" stroke="currentColor" strokeOpacity="0.2" strokeWidth="3" />
    <path d="M21 12a9 9 0 0 0-9-9" stroke="currentColor" strokeWidth="3" strokeLinecap="round" />
  </svg>
);
