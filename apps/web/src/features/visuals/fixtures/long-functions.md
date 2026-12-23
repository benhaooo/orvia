先说明假设：时钟以当前时间 2026/12/19 01:27 为准；每轮番茄结束后休息一次，最后一轮结束后也休息（若最后一轮后不休息，可在“末轮后休息”里关掉）。
下面按以下假设计算：从 9:00 开始，每完成一个番茄休息一次；休息时长可以调整，轮到第 4 个番茄时会自动进行一次长休息。

```ui
const [pomos, setPomos] = useState(6)
const [workMin, setWorkMin] = useState(25)
const [shortMin, setShortMin] = useState(5)
const [longMin, setLongMin] = useState(15)
const [longEvery, setLongEvery] = useState(4)
const [lastRest, setLastRest] = useState(true)
const [startHour, setStartHour] = useState(9)

const toHM = m => {
  const h = Math.floor(m / 60) % 24
  const mm = m % 60
  return String(h).padStart(2, "0") + ":" + String(mm).padStart(2, "0")
}

// 生成日程：第 i 个番茄结束后休息（长休息按 longEvery 判断）
const build = () => {
  const rows = []
  let t = startHour * 60
  for (let i = 1; i <= pomos; i++) {
    const wEnd = t + workMin
    rows.push({ n: i, type: "番茄", start: t, end: wEnd })
    t = wEnd
    const isLong = longEvery > 0 && i % longEvery === 0
    const isLast = i === pomos
    if (!isLast || lastRest) {
      const r = isLong ? longMin : shortMin
      rows.push({ n: i, type: isLong ? "长休息" : "休息", start: t, end: t + r })
      t += r
    }
  }
  return { rows, end: t, total: t - startHour * 60 }
}
const plan = build()
const workTotal = pomos * workMin
const restTotal = plan.total - workTotal
const longCount = longEvery > 0 ? Math.floor(pomos / longEvery) : 0
const chartData = plan.rows.map(r => ({
  name: (r.type === "番茄" ? "番茄" : r.type) + r.n,
  minutes: r.end - r.start,
  kind: r.type === "番茄" ? "专注" : "休息",
  range: toHM(r.start) + "–" + toHM(r.end)
}))
```

<box gap={4}>
  <row justify="between">
    <title>番茄钟 · 今日计划</title>
    <badge color="info">9:00 开始</badge>
  </row>

  <slider label="今天要做几个番茄" value={pomos} onChange={setPomos} min={1} max={12} step={1} suffix=" 个"/>
  <slider label="每个番茄时长" value={workMin} onChange={setWorkMin} min={15} max={60} step={5} suffix=" 分钟"/>
  <slider label="短休息" value={shortMin} onChange={setShortMin} min={3} max={15} step={1} suffix=" 分钟"/>
  <slider label="长休息" value={longMin} onChange={setLongMin} min={10} max={30} step={5} suffix=" 分钟"/>
  <slider label="每几个番茄后长休息" value={longEvery} onChange={setLongEvery} min={0} max={6} step={1} suffix=" 个（0=不安排）"/>
  <slider label="开始时间" value={startHour} onChange={setStartHour} min={6} max={14} step={1} suffix=":00"/>
  <switch checked={lastRest} onChange={setLastRest}>最后一个番茄后也休息</switch>

  <grid columns={3}>
    <card>
      <caption>预计结束时间</caption>
      <title size="2xl">{toHM(plan.end)}</title>
    </card>
    <card>
      <caption>全天总时长</caption>
      <title size="2xl">{plan.total} 分钟</title>
      <caption>约 {Math.floor(plan.total / 60)} 小时 {plan.total % 60} 分钟</caption>
    </card>
    <card>
      <caption>专注 / 休息</caption>
      <title size="2xl">{workTotal} / {restTotal}</title>
      <caption>专注 {workTotal} 分钟 · 休息 {restTotal} 分钟</caption>
    </card>
  </grid>

  <row justify="between">
    <text>共 {pomos} 个番茄，长休息 {longCount} 次</text>
    <caption>专注占比 {Math.round(workTotal / plan.total * 100)}%</caption>
  </row>

<chart type="bar" x="name" series={[{key:"minutes", label:"分钟", suffix:" 分钟"}]} data={chartData}/>

  <table>
    <table-row header>
      <table-cell>时段</table-cell>
      <table-cell>类型</table-cell>
      <table-cell align="end">开始</table-cell>
      <table-cell align="end">结束</table-cell>
      <table-cell align="end">时长</table-cell>
    </table-row>
    {#each plan.rows as r}
    <table-row>
      <table-cell>{r.type === "番茄" ? "番茄" + r.n : "· " + r.type}</table-cell>
      <table-cell>{r.type}</table-cell>
      <table-cell align="end">{toHM(r.start)}</table-cell>
      <table-cell align="end">{toHM(r.end)}</table-cell>
      <table-cell align="end">{r.end - r.start} 分钟</table-cell>
    </table-row>
    {/each}
  </table>

{#if plan.end > 18 * 60}
<text color="warning">结束时间已超过 18:00，可以少安排一两个番茄。</text>
{/if}

  <row gap={2}>
    <button onClick={() => ask(`按 ${pomos} 个番茄、每个 ${workMin} 分钟、短休 ${shortMin} 分钟、长休 ${longMin} 分钟（每 ${longEvery} 个一次），从 ${startHour}:00 开始，写一份今日番茄计划，预计 ${toHM(plan.end)} 结束`)}>生成今日计划文案</button>
    <button variant="outline" onClick={() => copy(plan.rows.map(r => `${toHM(r.start)}-${toHM(r.end)} ${r.type}${r.type === "番茄" ? r.n : ""}`).join("\n"))}>复制时间表</button>
  </row>
</box>
