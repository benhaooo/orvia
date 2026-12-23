import { Table, Td, Th, Tr } from "@/ui";

import type { ChartModel } from "./model";

export function DataTable({ model }: { model: ChartModel }) {
  return (
    <div className="max-h-72 overflow-y-auto">
      <Table minWidth={(model.series.length + 1) * 88}>
        <thead>
          <Tr>
            <Th className="pl-0!">名称</Th>
            {model.series.map((s) => (
              <Th key={s.key} className="text-right! last:pr-0!">
                {s.label}
              </Th>
            ))}
          </Tr>
        </thead>
        <tbody>
          {model.rows.map((r, i) => (
            // oxlint-disable-next-line react/no-array-index-key -- 名称可能重复，行没有别的标识
            <Tr key={i} className="transition-colors hover:bg-hover/50">
              <Td className="py-1.5! pl-0!">{r.name}</Td>
              {r.values.map((v, k) => (
                <Td
                  key={model.series[k].key}
                  className="py-1.5! text-right tabular-nums last:pr-0!"
                >
                  {v === null ? "—" : model.series[k].format(v)}
                </Td>
              ))}
            </Tr>
          ))}
        </tbody>
      </Table>
    </div>
  );
}
