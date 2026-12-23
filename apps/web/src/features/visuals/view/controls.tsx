import { useState, type ReactNode } from "react";

import {
  Button as UiButton,
  Checkbox as UiCheckbox,
  Input as UiInput,
  Radio as UiRadio,
  RadioGroup as UiRadioGroup,
  Segmented,
  Select as UiSelect,
  Slider as UiSlider,
  Switch as UiSwitch,
  Textarea as UiTextarea,
} from "@/ui";

import { measure, number, options, pick, text, type ViewProps } from "./props";

/** 写了 label 的控件，把它显示在控件上方。grow 表示放在 row 里时要占满剩下的宽度。 */
function Labelled({
  label,
  end,
  grow,
  children,
}: {
  label?: string;
  end?: string;
  grow?: boolean;
  children: ReactNode;
}) {
  return (
    <div className="min-w-0" data-field={grow ? "grow" : "fit"}>
      {label && (
        <div className="mb-1.5 flex justify-between gap-3 text-[13.5px] text-muted">
          <span>{label}</span>
          {end && <span className="font-medium text-fg tabular-nums">{end}</span>}
        </div>
      )}
      {children}
    </div>
  );
}

const VARIANT: Record<string, "primary" | "secondary" | "ghost"> = {
  solid: "primary",
  outline: "secondary",
  ghost: "ghost",
};

export const Button = ({ props, fire, children }: ViewProps) => (
  <UiButton
    size={props.size === "sm" ? "sm" : "md"}
    variant={props.color === "danger" ? "danger" : pick(VARIANT, props.variant, "secondary")}
    disabled={!!props.disabled}
    onClick={() => fire("onClick")}
  >
    {children}
  </UiButton>
);

/** 选项的值可以是数字或对象，组件里一律用下标，触发时再换回原值。 */
export function SegmentedControl({ props, fire }: ViewProps) {
  const list = options(props.options);
  const label = text(props.label);
  return (
    <Labelled label={label}>
      <Segmented
        aria-label={label}
        disabled={!!props.disabled}
        value={list.findIndex((o) => o.value === props.value)}
        options={list.map((o, i) => ({ value: i, label: o.label }))}
        onChange={(i) => fire("onChange", list[i].value)}
      />
    </Labelled>
  );
}

export function Select({ props, fire }: ViewProps) {
  const list = options(props.options);
  const label = text(props.label);
  const at = list.findIndex((o) => o.value === props.value);
  return (
    <Labelled label={label}>
      <UiSelect
        aria-label={label ?? "请选择"}
        placeholder={text(props.placeholder) ?? "请选择"}
        disabled={!!props.disabled}
        className="max-w-full min-w-40"
        value={at < 0 ? "" : String(at)}
        options={list.map((o, i) => ({ value: String(i), label: o.label }))}
        onChange={(i) => fire("onChange", list[Number(i)].value)}
      />
    </Labelled>
  );
}

export function RadioGroup({ node, props, fire, children }: ViewProps) {
  // 两种写法都认：`options={[…]}`，或者里面放 `<radio value="a">…</radio>`。
  const list = options(props.options);
  const nested = node.children.flatMap((c) =>
    "tag" in c && c.tag === "radio" ? [c.props.value] : [],
  );
  const values = [...list.map((o) => o.value), ...nested];
  const label = text(props.label);
  return (
    <Labelled label={label}>
      <UiRadioGroup
        aria-label={label}
        disabled={!!props.disabled}
        value={text(props.value) ?? ""}
        onChange={(v) =>
          fire(
            "onChange",
            values.find((x) => String(x) === v),
          )
        }
      >
        {list.map((o) => (
          <UiRadio key={String(o.value)} value={String(o.value)}>
            {o.label}
          </UiRadio>
        ))}
        {children}
      </UiRadioGroup>
    </Labelled>
  );
}

export const Radio = ({ props, children }: ViewProps) => (
  <UiRadio value={text(props.value) ?? ""}>{children}</UiRadio>
);

const labelOf = (props: ViewProps["props"], children: ReactNode) => text(props.label) ?? children;

export const Checkbox = ({ props, fire, children }: ViewProps) => (
  <label className="flex items-start gap-2.5 text-[15px]">
    <UiCheckbox
      className="mt-[3px]"
      checked={!!(props.checked ?? props.value)}
      disabled={!!props.disabled}
      onChange={(v) => fire("onChange", v)}
    />
    <span className="min-w-0">{labelOf(props, children)}</span>
  </label>
);

export const Switch = ({ props, fire, children }: ViewProps) => (
  <label className="flex items-center gap-2.5 text-[15px]">
    <UiSwitch
      checked={!!(props.checked ?? props.value)}
      disabled={!!props.disabled}
      onChange={(v) => fire("onChange", v)}
    />
    <span className="min-w-0">{labelOf(props, children)}</span>
  </label>
);

export function Slider({ props, fire }: ViewProps) {
  // 值要经过沙箱才会更新，拖动时先显示手上的值，避免滑块往回跳。
  const [draft, setDraft] = useState<number | null>(null);
  const min = number(props.min) ?? 0;
  const max = Math.max(number(props.max) ?? 100, min);
  const step = number(props.step) ?? 1;
  const value = draft ?? number(props.value) ?? min;
  const label = text(props.label);
  return (
    <Labelled
      grow
      label={label}
      end={props.showValue === false ? undefined : measure(props, value)}
    >
      <UiSlider
        aria-label={label ?? "数值"}
        min={min}
        max={max}
        step={step > 0 ? step : 1}
        value={value}
        disabled={!!props.disabled}
        onChange={(v) => {
          setDraft(v);
          fire("onChange", v);
        }}
        onCommit={() => setDraft(null)}
      />
    </Labelled>
  );
}

/** 编辑期间以输入框里的文字为准：值要经过沙箱才会更新，直接用它会让光标跳动、打断输入法。 */
function useDraft(props: ViewProps["props"], change: (v: string) => void) {
  const [draft, setDraft] = useState<string | null>(null);
  return {
    value: draft ?? text(props.value) ?? "",
    placeholder: text(props.placeholder),
    disabled: !!props.disabled,
    "aria-label": text(props.label) ?? text(props.placeholder) ?? "输入",
    onChange: (e: { target: { value: string } }) => {
      setDraft(e.target.value);
      change(e.target.value);
    },
    onBlur: () => setDraft(null),
  };
}

const INPUT_TYPES: Record<string, string> = { number: "number", date: "date", time: "time" };

export function Input({ props, fire }: ViewProps) {
  const type = pick(INPUT_TYPES, props.type, "text");
  const field = useDraft(props, (v) => fire("onChange", type === "number" ? Number(v) : v));
  return (
    <Labelled grow label={text(props.label)}>
      <UiInput type={type} {...field} />
    </Labelled>
  );
}

export function Textarea({ props, fire }: ViewProps) {
  const field = useDraft(props, (v) => fire("onChange", v));
  return (
    <Labelled grow label={text(props.label)}>
      <UiTextarea rows={Math.min(number(props.rows) ?? 3, 12)} {...field} />
    </Labelled>
  );
}
