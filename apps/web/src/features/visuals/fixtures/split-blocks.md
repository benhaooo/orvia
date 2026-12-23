这是一个上线检查清单界面：五步依次解锁，完成前一步后才能标记下一步，顶部同时显示已完成的步数。

```ui
const STEPS = [
  {key:"review", label:"代码评审", desc:"至少 1 人通过评审，无未解决的阻塞意见"},
  {key:"test", label:"自动测试", desc:"单元测试和集成测试全部通过"},
  {key:"staging", label:"预发验证", desc:"预发环境回归通过，核心链路正常"},
  {key:"canary", label:"灰度 10%", desc:"观察 30 分钟，无报错和异常指标"},
  {key:"full", label:"全量", desc:"全量发布完成并确认线上正常"}
]
const [done, setDone] = useState({})
const toggle = k => setDone(prev => ({...prev, [k]: !prev[k]}))
const firstUndone = STEPS.findIndex(s => !done[s.key])
const unlockedCount = firstUndone === -1 ? STEPS.length : firstUndone + 1
const completedCount = STEPS.filter(s => done[s.key]).length
const allDone = completedCount === STEPS.length
```

<box gap={4}>
  <row justify="between">
    <title>上线检查流程</title>
    <badge color={allDone ? "success" : "info"}>{allDone ? "可以上线" : `已完成 ${completedCount}/${STEPS.length}`}</badge>
  </row>
  <progress value={completedCount} max={STEPS.length} label="整体进度" showValue/>
  {#each STEPS as s, i}
    <card>
      <row justify="between">
        <row gap={2}>
          {#if done[s.key]}<icon name="check-circle"/>
          {:else}<icon name={i < unlockedCount ? "clock" : "alert-triangle"}/>{/if}
          <bold>{i + 1}. {s.label}</bold>
        </row>
        <checkbox checked={!!done[s.key]} disabled={i >= unlockedCount} onChange={() => toggle(s.key)}>{done[s.key] ? "已完成" : "标记完成"}</checkbox>
      </row>
      <caption>{s.desc}</caption>
      {#if i >= unlockedCount}<text color="secondary" size="sm">前一步完成后才能标记</text>{/if}
    </card>
  {/each}
  <button variant="ghost" onClick={() => setDone({})}>重置全部</button>
</box>
