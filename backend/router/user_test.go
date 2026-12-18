package router

import (
	"net/http"
	"testing"
)

type userResp struct {
	ID          uint   `json:"id"`
	Username    string `json:"username"`
	Role        string `json:"role"`
	UUID        string `json:"uuid"`
	PlanID      uint   `json:"plan_id"`
	TrafficUp   int64  `json:"traffic_up"`
	TrafficDown int64  `json:"traffic_down"`
	Status      string `json:"status"`
}

type planResp struct {
	ID        uint   `json:"id"`
	GroupIDs  []uint `json:"group_ids"`
	UserCount int64  `json:"user_count"`
}

func TestPlanAPI(t *testing.T) {
	r, password := newTestRouter(t)
	h := login(t, r, password)

	group := decode[groupResp](t, do(r, "POST", "/api/groups", `{"name":"香港"}`, h).Body.Bytes())
	for _, body := range []string{`{"name":""}`, `{"name":"x","traffic_limit":-1}`, `{"name":"x","speed_limit":100001}`, `{"name":"x","device_limit":-1}`} {
		if w := do(r, "POST", "/api/plans", body, h); w.Code != http.StatusBadRequest {
			t.Fatalf("创建套餐 %s: 期望 400，得到 %d", body, w.Code)
		}
	}
	if w := do(r, "POST", "/api/plans", `{"name":"x","group_ids":[999]}`, h); w.Code != http.StatusBadRequest {
		t.Fatalf("套餐带不存在的分组: 期望 400，得到 %d", w.Code)
	}
	w := do(r, "POST", "/api/plans", `{"name":"基础版","group_ids":[`+itoa(group.ID)+`,`+itoa(group.ID)+`],"traffic_limit":100}`, h)
	plan := decode[planResp](t, w.Body.Bytes())
	if w.Code != http.StatusOK || len(plan.GroupIDs) != 1 {
		t.Fatalf("创建套餐: %d %s", w.Code, w.Body)
	}
	if w := do(r, "POST", "/api/plans", `{"name":"基础版"}`, h); w.Code != http.StatusConflict {
		t.Fatalf("重名套餐: 期望 409，得到 %d", w.Code)
	}
	if w := do(r, "DELETE", "/api/groups/"+itoa(group.ID), "", h); w.Code != http.StatusConflict {
		t.Fatalf("删除被套餐使用的分组: 期望 409，得到 %d", w.Code)
	}

	user := decode[userResp](t, do(r, "POST", "/api/users", `{"username":"alice","role":"user","enabled":true,"plan_id":`+itoa(plan.ID)+`}`, h).Body.Bytes())
	if user.Status != "active" {
		t.Fatalf("有套餐的启用用户应为正常: %+v", user)
	}
	if w := do(r, "DELETE", "/api/plans/"+itoa(plan.ID), "", h); w.Code != http.StatusConflict {
		t.Fatalf("删除有用户的套餐: 期望 409，得到 %d", w.Code)
	}
	if plans := decode[[]planResp](t, do(r, "GET", "/api/plans", "", h).Body.Bytes()); len(plans) != 1 || plans[0].UserCount != 1 {
		t.Fatalf("套餐列表应带用户数: %+v", plans)
	}

	if w := do(r, "DELETE", "/api/users/"+itoa(user.ID), "", h); w.Code != http.StatusOK {
		t.Fatalf("删除用户: %d", w.Code)
	}
	if w := do(r, "DELETE", "/api/plans/"+itoa(plan.ID), "", h); w.Code != http.StatusOK {
		t.Fatalf("删除没有用户的套餐: %d %s", w.Code, w.Body)
	}
	if w := do(r, "DELETE", "/api/groups/"+itoa(group.ID), "", h); w.Code != http.StatusOK {
		t.Fatalf("套餐删除后应能删除分组: %d", w.Code)
	}
}

func TestUserAPI(t *testing.T) {
	r, password := newTestRouter(t)
	h := login(t, r, password)
	me := decode[userResp](t, do(r, "GET", "/api/me", "", h).Body.Bytes())
	if me.Role != "admin" || me.ID == 0 {
		t.Fatalf("/api/me 应返回 id 和角色: %+v", me)
	}

	for _, body := range []string{
		`{"username":"","role":"user"}`,
		`{"username":"bob","role":"staff"}`,
		`{"username":"bob","role":"admin"}`,
		`{"username":"bob","role":"admin","password":"short"}`,
		`{"username":"bob","role":"user","plan_id":999}`,
		`{"username":"bob","role":"user","expire_at":"2027-01-01"}`,
	} {
		if w := do(r, "POST", "/api/users", body, h); w.Code != http.StatusBadRequest {
			t.Fatalf("创建用户 %s: 期望 400，得到 %d %s", body, w.Code, w.Body)
		}
	}
	if w := do(r, "POST", "/api/users", `{"username":"admin","role":"user"}`, h); w.Code != http.StatusConflict {
		t.Fatalf("重名用户: 期望 409，得到 %d", w.Code)
	}

	// 普通用户填了密码也不能登录
	w := do(r, "POST", "/api/users", `{"username":"bob","role":"user","password":"bob-password","enabled":true,"expire_at":"2020-01-01T00:00:00+08:00"}`, h)
	bob := decode[userResp](t, w.Body.Bytes())
	if w.Code != http.StatusOK || bob.Status != "no_plan" || len(bob.UUID) != 36 {
		t.Fatalf("创建普通用户: %d %s", w.Code, w.Body)
	}
	if w := do(r, "POST", "/api/login", `{"username":"bob","password":"bob-password"}`, nil); w.Code != http.StatusUnauthorized {
		t.Fatalf("普通用户登录: 期望 401，得到 %d", w.Code)
	}

	// 第二个管理员能登录；被降级后已签发的令牌立即失效，再升回管理员时必须重新设置密码
	carol := decode[userResp](t, do(r, "POST", "/api/users", `{"username":"carol","role":"admin","password":"carol-password","enabled":true}`, h).Body.Bytes())
	w = do(r, "POST", "/api/login", `{"username":"carol","password":"carol-password"}`, nil)
	carolH := map[string]string{"Authorization": "Bearer " + decode[struct {
		Token string `json:"token"`
	}](t, w.Body.Bytes()).Token}
	if w := do(r, "GET", "/api/me", "", carolH); w.Code != http.StatusOK {
		t.Fatalf("第二个管理员: %d", w.Code)
	}
	if w := do(r, "PUT", "/api/users/"+itoa(carol.ID), `{"username":"carol","role":"user","enabled":true}`, h); w.Code != http.StatusOK {
		t.Fatalf("降级管理员: %d %s", w.Code, w.Body)
	}
	if w := do(r, "GET", "/api/me", "", carolH); w.Code != http.StatusUnauthorized {
		t.Fatalf("降级后旧令牌: 期望 401，得到 %d", w.Code)
	}
	if w := do(r, "PUT", "/api/users/"+itoa(carol.ID), `{"username":"carol","role":"admin","enabled":true}`, h); w.Code != http.StatusBadRequest {
		t.Fatalf("升为管理员不设密码: 期望 400，得到 %d", w.Code)
	}

	self := "/api/users/" + itoa(me.ID)
	for name, body := range map[string]string{
		"禁用自己": `{"username":"admin","role":"admin","enabled":false}`,
		"降级自己": `{"username":"admin","role":"user","enabled":true}`,
	} {
		if w := do(r, "PUT", self, body, h); w.Code != http.StatusForbidden {
			t.Fatalf("%s: 期望 403，得到 %d", name, w.Code)
		}
	}
	if w := do(r, "DELETE", self, "", h); w.Code != http.StatusForbidden {
		t.Fatalf("删除自己: 期望 403，得到 %d", w.Code)
	}
	if w := do(r, "PUT", self, `{"username":"root","role":"admin","enabled":true}`, h); w.Code != http.StatusOK {
		t.Fatalf("不填密码修改自己的用户名: %d %s", w.Code, w.Body)
	}
	if w := do(r, "POST", "/api/login", `{"username":"root","password":"`+password+`"}`, nil); w.Code != http.StatusOK {
		t.Fatalf("改名后用原密码登录: %d", w.Code)
	}

	reset := decode[userResp](t, do(r, "POST", "/api/users/"+itoa(bob.ID)+"/uuid", "", h).Body.Bytes())
	if reset.UUID == bob.UUID || len(reset.UUID) != 36 {
		t.Fatalf("重置凭据后 UUID 应变化: %s → %s", bob.UUID, reset.UUID)
	}
	if w := do(r, "POST", "/api/users/999/traffic/reset", "", h); w.Code != http.StatusNotFound {
		t.Fatalf("重置不存在用户的流量: 期望 404，得到 %d", w.Code)
	}

	for _, query := range []string{"?page=0", "?size=30", "?status=x", "?role=x", "?plan=abc", "?plan=0"} {
		if w := do(r, "GET", "/api/users"+query, "", h); w.Code != http.StatusBadRequest {
			t.Fatalf("列表参数 %s: 期望 400，得到 %d", query, w.Code)
		}
	}
	list := decode[struct {
		Items []userResp `json:"items"`
		Total int64      `json:"total"`
	}](t, do(r, "GET", "/api/users?role=admin&size=50", "", h).Body.Bytes())
	if list.Total != 1 || len(list.Items) != 1 || list.Items[0].Username != "root" {
		t.Fatalf("按角色筛选: %+v", list)
	}
}
