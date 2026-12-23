import { useState } from "react";

import { IconButton, cx } from "@/ui";
import { Chart as ChartIcon, TableIcon } from "@/ui/icons";

import { FRAME } from "../frame";
import { textWidth, useWidth } from "../measure";
import { fade, m } from "../motion";
import type { ViewProps } from "../props";
import { Cartesian, HEIGHT } from "./Cartesian";
import { DataTable } from "./DataTable";
import { HorizontalBars } from "./HorizontalBars";
import { chartModel, type ChartModel } from "./model";
import { Outline } from "./Outline";
import { Pie } from "./Pie";

export function Chart({ props }: ViewProps) {
  const [table, setTable] = useState(false);
  /** 鼠标在图例上指着第几个系列。 */
  const [focus, setFocus] = useState<number | null>(null);
  const [ref, width] = useWidth();
  const model = chartModel(props);
  if (!model) return null;
  const { series, type } = model;
  const waiting = model.rows.length === 0;
  return (
    <figure ref={ref} className={FRAME}>
      <figcaption className="mb-3 flex min-h-7 items-center gap-x-4 gap-y-1">
        <span className="flex min-w-0 flex-1 flex-wrap gap-x-4 gap-y-1 text-[13.5px]">
          {series.length === 1 ? (
            <span className="font-medium">{series[0].label}</span>
          ) : (
            series.map((s, i) => (
              <m.span
                key={s.key}
                className="flex items-center gap-1.5 text-muted"
                initial={false}
                animate={fade(focus !== null && focus !== i, 0.4)}
                onPointerMove={() => setFocus(i)}
                onPointerLeave={() => setFocus(null)}
              >
                <span className="h-2 w-2 rounded-full" style={{ background: s.color }} />
                {s.label}
              </m.span>
            ))
          )}
        </span>
        <IconButton
          label={table ? "看图表" : "看数据表"}
          // 数据写完前先占着位置，免得它出现时标题跳一下。
          className={cx("-mr-1.5 h-7 w-7 text-faint", waiting && "invisible")}
          onClick={() => setTable(!table)}
        >
          {table ? <ChartIcon className="h-3.5 w-3.5" /> : <TableIcon className="h-3.5 w-3.5" />}
        </IconButton>
      </figcaption>
      {waiting ? (
        <Outline model={model} />
      ) : table ? (
        <DataTable model={model} />
      ) : type === "pie" ? (
        <Pie model={model} />
      ) : type === "bar" && (model.horizontal || crowded(model, width)) ? (
        <HorizontalBars model={model} focus={focus} />
      ) : (
        <div style={{ minHeight: HEIGHT }}>
          {width > 0 && <Cartesian model={model} width={width} focus={focus} />}
        </div>
      )}
    </figure>
  );
}

/** 柱子不多、但名称在下方排不开时改用横向，否则会有名称显示不出来。 */
const crowded = ({ rows }: ChartModel, width: number) =>
  rows.length <= 12 && rows.some((r) => textWidth(r.name, 12) + 10 > (width - 50) / rows.length);
