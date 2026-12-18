package router

import (
	"net/http"
	"reflect"
	"strings"
	"testing"
)

type groupResp struct {
	ID        uint   `json:"id"`
	Name      string `json:"name"`
	NodeCount int64  `json:"node_count"`
}

type nodeGroupsResp struct {
	ID       uint   `json:"id"`
	Name     string `json:"name"`
	GroupIDs []uint `json:"group_ids"`
}

func TestNodeGroupCRUD(t *testing.T) {
	r, password := newTestRouter(t)
	h := login(t, r, password)

	if w := do(r, "GET", "/api/groups", "", nil); w.Code != http.StatusUnauthorized {
		t.Fatalf("未登录列出分组: 期望 401，得到 %d", w.Code)
	}
	for _, body := range []string{``, `[]`, `{}`, `{"name":"  "}`, `{"name":1}`, `{"name":"` + strings.Repeat("组", 256) + `"}`} {
		if w := do(r, "POST", "/api/groups", body, h); w.Code != http.StatusBadRequest {
			t.Fatalf("创建分组 %.40q: 期望 400，得到 %d", body, w.Code)
		}
	}

	w := do(r, "POST", "/api/groups", `{"name":" 香港 "}`, h)
	hk := decode[groupResp](t, w.Body.Bytes())
	if w.Code != http.StatusOK || hk.Name != "香港" || hk.NodeCount != 0 {
		t.Fatalf("创建分组: %d %s", w.Code, w.Body)
	}
	if w := do(r, "POST", "/api/groups", `{"name":"香港"}`, h); w.Code != http.StatusConflict {
		t.Fatalf("重名创建分组: 期望 409，得到 %d", w.Code)
	}
	vip := decode[groupResp](t, do(r, "POST", "/api/groups", `{"name":"VIP"}`, h).Body.Bytes())
	if w := do(r, "PUT", "/api/groups/"+itoa(vip.ID), `{"name":"香港"}`, h); w.Code != http.StatusConflict {
		t.Fatalf("分组改成已有名称: 期望 409，得到 %d", w.Code)
	}
	for _, path := range []string{"/api/groups/999", "/api/groups/abc", "/api/groups/0", "/api/groups/-1"} {
		if w := do(r, "PUT", path, `{"name":"x"}`, h); w.Code != http.StatusNotFound {
			t.Fatalf("PUT %s: 期望 404，得到 %d", path, w.Code)
		}
		if w := do(r, "DELETE", path, "", h); w.Code != http.StatusNotFound {
			t.Fatalf("DELETE %s: 期望 404，得到 %d", path, w.Code)
		}
	}

	// group_ids 含不存在的分组时整个创建回滚，节点不会留下
	if w := do(r, "POST", "/api/nodes", `{"name":"东京","address":"x","group_ids":[`+itoa(hk.ID)+`,999]}`, h); w.Code != http.StatusBadRequest {
		t.Fatalf("创建节点带不存在的分组: 期望 400，得到 %d", w.Code)
	}
	for _, groups := range []string{`"x"`, `[-1]`, `[1.5]`, `{}`} {
		if w := do(r, "POST", "/api/nodes", `{"name":"东京","address":"x","group_ids":`+groups+`}`, h); w.Code != http.StatusBadRequest {
			t.Fatalf("group_ids=%s: 期望 400，得到 %d", groups, w.Code)
		}
	}
	if nodes := decode[[]nodeGroupsResp](t, do(r, "GET", "/api/nodes", "", h).Body.Bytes()); len(nodes) != 0 {
		t.Fatalf("失败的创建不应留下节点: %+v", nodes)
	}

	both := []uint{hk.ID, vip.ID}
	w = do(r, "POST", "/api/nodes", `{"name":"东京","address":"x","group_ids":[`+itoa(vip.ID)+`,`+itoa(hk.ID)+`,`+itoa(vip.ID)+`]}`, h)
	tokyo := decode[nodeGroupsResp](t, w.Body.Bytes())
	if w.Code != http.StatusOK || !reflect.DeepEqual(tokyo.GroupIDs, both) {
		t.Fatalf("创建节点应去重升序保存分组: %d %s", w.Code, w.Body)
	}
	sg := decode[nodeGroupsResp](t, do(r, "POST", "/api/nodes", `{"name":"新加坡","address":"x","group_ids":null}`, h).Body.Bytes())
	if sg.GroupIDs == nil || len(sg.GroupIDs) != 0 {
		t.Fatalf("未分组节点应返回空数组: %+v", sg)
	}
	if w := do(r, "PUT", "/api/nodes/"+itoa(sg.ID), `{"name":"新加坡","address":"x","group_ids":[`+itoa(hk.ID)+`]}`, h); w.Code != http.StatusOK {
		t.Fatalf("修改节点分组: %d %s", w.Code, w.Body)
	}
	counts := func() map[string]int64 {
		m := map[string]int64{}
		for _, g := range decode[[]groupResp](t, do(r, "GET", "/api/groups", "", h).Body.Bytes()) {
			m[g.Name] = g.NodeCount
		}
		return m
	}
	if got := counts(); !reflect.DeepEqual(got, map[string]int64{"香港": 2, "VIP": 1}) {
		t.Fatalf("分组节点数: %v", got)
	}

	// 修改时整体替换：省略 group_ids 即清空；带不存在的分组时保持原样
	if w := do(r, "PUT", "/api/nodes/"+itoa(tokyo.ID), `{"name":"东京","address":"x","group_ids":[999]}`, h); w.Code != http.StatusBadRequest {
		t.Fatalf("修改节点带不存在的分组: 期望 400，得到 %d", w.Code)
	}
	if got := decode[nodeGroupsResp](t, do(r, "GET", "/api/nodes/"+itoa(tokyo.ID), "", h).Body.Bytes()); !reflect.DeepEqual(got.GroupIDs, both) {
		t.Fatalf("修改失败后分组应不变: %+v", got)
	}
	w = do(r, "PUT", "/api/nodes/"+itoa(tokyo.ID), `{"name":"东京","address":"x"}`, h)
	if got := decode[nodeGroupsResp](t, w.Body.Bytes()); w.Code != http.StatusOK || len(got.GroupIDs) != 0 {
		t.Fatalf("省略 group_ids 应清空分组: %d %s", w.Code, w.Body)
	}
	do(r, "PUT", "/api/nodes/"+itoa(tokyo.ID), `{"name":"东京","address":"x","group_ids":[`+itoa(hk.ID)+`,`+itoa(vip.ID)+`]}`, h)

	// 删除分组只删关系，节点保留；删除节点也删掉它的关系
	if w := do(r, "DELETE", "/api/groups/"+itoa(hk.ID), "", h); w.Code != http.StatusOK {
		t.Fatalf("删除分组: %d %s", w.Code, w.Body)
	}
	nodes := decode[[]nodeGroupsResp](t, do(r, "GET", "/api/nodes", "", h).Body.Bytes())
	if len(nodes) != 2 || !reflect.DeepEqual(nodes[0].GroupIDs, []uint{vip.ID}) || len(nodes[1].GroupIDs) != 0 {
		t.Fatalf("删除分组后节点: %+v", nodes)
	}
	if w := do(r, "DELETE", "/api/nodes/"+itoa(tokyo.ID), "", h); w.Code != http.StatusOK {
		t.Fatalf("删除节点: %d", w.Code)
	}
	if got := counts(); !reflect.DeepEqual(got, map[string]int64{"VIP": 0}) {
		t.Fatalf("删除节点后分组节点数: %v", got)
	}
}
