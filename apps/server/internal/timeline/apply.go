package timeline

import "slices"

// Apply 按网页的规则处理一次推送，返回新的列表。网页的实现在 apps/web/src/features/chat/timeline.ts，
// 两边用同一份用例测试：testdata/apply.json。
func Apply(items []Item, p Push) []Item {
	switch p := p.(type) {
	case Put:
		i := index(items, p.Item.base().Key)
		switch {
		case i < 0:
			return insert(items, p.Item)
		case items[i].finished() && !p.Item.finished():
			return items
		case p.Move:
			return insert(slices.Delete(items, i, i+1), p.Item)
		}
		items[i] = p.Item
	case Text:
		i := index(items, p.Key)
		if i < 0 {
			return insert(items, &Assistant{Base: Base{KindAssistant, p.Key, &p.RunID}, Text: p.Delta})
		}
		if a, ok := items[i].(*Assistant); ok && !a.Done {
			a.Text += p.Delta
		}
	}
	return items
}

// insert 放入新的一项：放在它那个 run 的最后一项后面。回复途中，别人的消息可能已经排在后面等待，或者取消了。
// 这个 run 还没有内容，或者它不属于任何 run 时，放到末尾。
func insert(items []Item, it Item) []Item {
	at := len(items)
	if id := it.base().RunID; id != nil {
		for i, x := range slices.Backward(items) {
			if other := x.base().RunID; other != nil && *other == *id {
				at = i + 1
				break
			}
		}
	}
	return slices.Insert(items, at, it)
}

// Fill 用实时缓冲补全正在执行的 run：stored 是从数据库生成的条目，pushes 是这个 run 到目前为止的全部推送。
// 数据库里已有的项以数据库为准。缓冲只补没有的项，例如正在写的文字，位置和推送的先后一致。
func Fill(stored []Item, pushes []Push) []Item {
	var live []Item
	for _, p := range pushes {
		live = Apply(live, p)
	}
	// 模型一次要用几个工具时，末尾的可能还没开始，正在看的网页也还没收到它们，所以快照里也不放。
	for len(stored) > 0 {
		t, ok := stored[len(stored)-1].(*Tool)
		if !ok || t.Done || index(live, t.Key) >= 0 {
			break
		}
		stored = stored[:len(stored)-1]
	}
	at := 0
	for _, it := range live {
		if i := index(stored, it.base().Key); i >= 0 {
			// 只前进不后退：并发的工具里有一个要确认时，数据库里的卡片排在它后面，比推送的位置靠前。
			at = max(at, i+1)
			continue
		}
		stored = slices.Insert(stored, at, it)
		at++
	}
	return stored
}
