Go 语言没有 `while` 关键字，只有 `for` 一种循环；`for` 有三种写法：带条件的、经典三段式的、无条件（相当于死循环）。`range` 是 `for` 的一个子句，专门遍历字符串、切片、map、通道等。下面三段可以切换查看，说明文字会跟着变。
Go 里只有 `for` 一个循环关键字，没有 `while`，所以“while 风格”就是 `for 条件 {}`。三段示例都按 Go 1.22 的语义写（每轮迭代有独立的循环变量），切换选项即可查看对应代码和要点。

```ui
const [kind, setKind] = useState("while")
const OPTIONS = [
  {label:"for 条件（while 风格）", value:"while"},
  {label:"for 三段式", value:"classic"},
  {label:"for range", value:"range"}
]
const CODE = {
  while: `n := 1
for n < 100 {
    n *= 2
}
fmt.Println(n) // 128

// 无条件 = 死循环，用 break 退出
for {
    if done() {
        break
    }
}`,
  classic: `nums := []int{3, 1, 4}
sum := 0
for i := 0; i < len(nums); i++ {
    sum += nums[i]
}
fmt.Println(sum) // 8

// 写在 for 头部，作用域仅限循环
for i, j := 0, len(nums)-1; i < j; i, j = i+1, j-1 {
    nums[i], nums[j] = nums[j], nums[i]
}`,
  range: `nums := []int{3, 1, 4}
for i, v := range nums {
    fmt.Println(i, v) // 下标, 值
}
for _, v := range nums { // 只要值
    fmt.Println(v)
}
m := map[string]int{"a": 1}
for k, v := range m { // map 遍历顺序是随机的
    fmt.Println(k, v)
}
for range 3 { // Go 1.22+：数字范围，跑 3 次
    fmt.Println("hi")
}
for r := range "Go" { // 字符串：给的是字节下标 + rune
    fmt.Println(r)
}`
}
const INFO = {
  while: {
    title: "for 条件 {}：条件为真就继续",
    points: [
      "没有 while 关键字，Go 用 for 条件 {} 表达 while / do-while 的逻辑。",
      "先判断后执行，相当于 while；需要先执行再判断时，把判断放循环末尾并用 for { } + break。",
      "循环变量在循环外声明，退出后仍可访问（上面能打印出 n）。",
      "适合条件驱动、次数未知的场景，如翻倍直到超过阈值、读流直到 EOF。"
    ]
  },
  classic: {
    title: "for 初始化; 条件; 后置 {}：计数循环",
    points: [
      "最接近 C/Java 的写法，适合按次数或按下标访问，按下标随机访问、倒序、跳步都很方便。",
      "初始化和后置语句都可省略，例如 for ; i < n; i++ {} 或 for i < n {}。",
      "初始化里声明的变量只在 for 语句内可见。",
      "操作多个切片下标时常用，但索引容易越界，记得检查边界。"
    ]
  },
  range: {
    title: "for ... range 集合：遍历每个元素",
    points: [
      "range 不是独立语句，而是 for 的子句，用于切片、数组、字符串、map、通道、函数（Go 1.23）、整数（Go 1.22 起）。",
      "切片/数组给 下标 + 元素；只要下标用 for i := range s；只要值用 for _, v := range s。",
      "字符串按 UTF-8 解码，下标是字节偏移，值是 rune；中文字符的下标会跳。",
      "map 顺序随机；遍历通道会一直阻塞到通道关闭。",
      "range 给的是副本，改 v 不改原元素，要改请用 s[i] = ...。",
      "Go 1.22 起每轮迭代有独立循环变量，闭包里捕获 v 不再是经典坑。"
    ]
  }
}
const cur = INFO[kind]
<box gap={4}>
  <row justify="between">
    <title>Go 的循环：for 的三种用法</title>
    <badge color="info">Go 1.22+</badge>
  </row>
  <segmented-control label="查看哪一种" value={kind} onChange={setKind} options={OPTIONS}/>
  <card>
    <row justify="between">
      <bold>{cur.title}</bold>
      <caption>Go 代码</caption>
    </row>
    <code>{CODE[kind]}</code>
  </card>
  <card>
    <bold>要点</bold>
    <list>
      {#each cur.points as p}
        <list-item>{p}</list-item>
      {/each}
    </list>
  </card>
  <caption>一句话区分：需要「条件是啥」用 for 条件；需要「第几次」用三段式；需要「每个元素」用 range。</caption>
</box>
```
