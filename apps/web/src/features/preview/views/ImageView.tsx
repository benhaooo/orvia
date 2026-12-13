import { previewContentUrl } from "../api";
import { Scroll, type ViewerProps } from "./common";

export function ImageView({ id, name }: ViewerProps) {
  return (
    <Scroll>
      <img
        src={previewContentUrl(id)}
        alt={name}
        className="mx-auto max-w-full rounded-lg shadow-sm"
      />
    </Scroll>
  );
}
