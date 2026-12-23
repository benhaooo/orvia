import { expect, it } from "vitest";

import type { UiNode } from "../types";
import { offsetOf, tracks } from "./grid";
import { size, type ElementNode } from "./props";
import { isBlank, ready } from "./ready";

const el = (tag: string, props = {}, children: UiNode[] = []): ElementNode => ({
  path: "",
  tag,
  props,
  on: [],
  children,
});
const cells = (n: number) => Array.from({ length: n }, () => el("box", { background: "blue" }));
const row = (n: number) => el("grid-row", {}, cells(n));

it("列的几种写法", () => {
  const of = (props: object) => tracks(el("grid", props));
  expect(of({})).toEqual({ shares: [1, 1], fixed: false });
  expect(of({ columns: 3 })).toEqual({ shares: [1, 1, 1], fixed: false });
  expect(of({ columns: 7 }).fixed).toBe(true);
  expect(of({ columns: [1.5, 1, 1] })).toEqual({ shares: [1.5, 1, 1], fixed: true });
  expect(of({ columns: "80px repeat(2, 1fr)" })).toEqual({ shares: [0.8, 1, 1], fixed: true });
  expect(of({ columns: 1e9 }).shares).toHaveLength(53);
  expect(tracks(el("grid", { columns: 3 }, [el("box", { span: 2 })])).fixed).toBe(true);
});

it("分行写时，列数以最长的一行为准", () => {
  const grid = (columns?: unknown) => el("grid", { columns }, [row(3), row(5)]);
  expect(tracks(grid())).toEqual({ shares: [1, 1, 1, 1, 1], fixed: true });
  expect(tracks(grid([1.5, 1, 1])).shares).toEqual([1.5, 1, 1, 1, 1]);
  const corner = el("grid-row", {}, [el("text"), ...cells(2)]);
  expect(tracks(el("grid", {}, [corner, row(3)])).shares).toEqual([1.4, 1, 1]);
  expect(offsetOf(row(4), 0, 5)).toBe(1);
  expect(offsetOf(row(4), 1, 5)).toBe(0);
});

it("没写完时，行列对齐的网格整行出现，居中的内容写完一项出现一项", () => {
  const shown = (tag: string, props: object, children: UiNode[]) =>
    ready(el(tag, { ...props, unfinished: true }, children)).length;
  const open = (props = {}) => el("text", { ...props, unfinished: true });
  expect(shown("grid", { columns: [1, 1, 1] }, cells(5))).toBe(3);
  expect(shown("grid", { columns: [1, 1, 1] }, [...cells(2), open()])).toBe(0);
  expect(shown("grid", { columns: 3 }, cells(5))).toBe(5);
  expect(shown("box", { align: "center" }, [el("title"), open()])).toBe(1);
  expect(shown("box", {}, [el("title"), open()])).toBe(2);
  expect(shown("box", {}, [el("title"), open({ align: "center" })])).toBe(1);
  expect(shown("box", { align: "center", height: 90 }, cells(2))).toBe(0);
  expect(ready(el("box", { align: "center", height: 90 }, [open()]))).toHaveLength(1);
});

it("宽高的单位", () => {
  expect(size("60%")).toEqual({ share: 60 });
  expect(size(80)).toEqual({ px: 80 });
  expect(size("80px")).toEqual({ px: 80 });
  expect(size("140%")).toEqual({ share: 100 });
  expect(size(1e9)).toEqual({ px: 800 });
  expect(size("auto")).toBeUndefined();
});

it("只有空的布局标签时算没有内容", () => {
  const text = { path: "", text: "字" };
  expect(isBlank(el("box", {}, [el("grid", {}, [el("grid-row")])]))).toBe(true);
  expect(isBlank(el("box", {}, [text]))).toBe(false);
  expect(isBlank(el("box", { background: "blue" }))).toBe(false);
  expect(isBlank(el("grid", { columns: [1, 1], unfinished: true }, [el("text", {}, [text])]))).toBe(
    true,
  );
});
