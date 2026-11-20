import { External } from "@/ui/icons";
import { parseSearch } from "../derive";

/** Search results as a list of documents linking to Feishu. */
export function SearchView({ text }: { text: string }) {
  const hits = parseSearch(text);
  if (hits.length === 0) return <p className="px-6 py-6 text-sm text-muted">{text}</p>;
  return (
    <ul className="divide-y divide-line">
      {hits.map((h, i) => (
        <li key={i}>
          <a href={h.url} target="_blank" rel="noreferrer" className="group block px-5 py-4 hover:bg-sunken/60">
            <div className="flex items-start gap-2">
              <span className="min-w-0 flex-1 text-[14.5px] font-medium group-hover:text-accent">{h.title}</span>
              <External className="mt-1 h-3.5 w-3.5 shrink-0 text-faint opacity-0 group-hover:opacity-100" />
            </div>
            {h.meta && <div className="mt-1 text-xs text-faint">{h.meta}</div>}
            {h.summary && <p className="mt-1.5 line-clamp-2 text-[13px] leading-relaxed text-muted">{h.summary}</p>}
          </a>
        </li>
      ))}
    </ul>
  );
}
