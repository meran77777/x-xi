package web

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service/panel"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service/shop"
)

func shopBot(n int, inbounds ...int) model.ShopBot {
	return model.ShopBot{Name: fmt.Sprintf("shop-%d", n), Token: fmt.Sprintf("%d:%035d", 100+n, n), Language: "fa", OperatorChats: "1", InboundIds: inbounds}
}

func (u *panelUser) addShop(path string, body any) int {
	u.t.Helper()
	var created struct{ Id int }
	if err := json.Unmarshal(u.must(http.MethodPost, "/shop/bots"+path, body).Obj, &created); err != nil {
		u.t.Fatal(err)
	}
	return created.Id
}

func (u *panelUser) shops() []shop.BotView {
	u.t.Helper()
	var bots []shop.BotView
	if err := json.Unmarshal(u.must(http.MethodGet, "/shop/bots", nil).Obj, &bots); err != nil {
		u.t.Fatal(err)
	}
	return bots
}

// Every route under a bot refuses another admin, and so do another bot's items under one's own bot.
func TestAdminsCannotReachEachOthersShops(t *testing.T) {
	var routes []apiRoute
	for _, r := range apiRoutes(t) {
		if strings.HasPrefix(r.Path, "/shop/bots") && strings.Contains(r.Path, ":id") {
			routes = append(routes, r)
		}
	}
	f := newAdminFixture(t)
	alices := f.alice.addShop("/add", shopBot(1, f.shared))
	bobs := f.bob.addShop("/add", shopBot(2, f.shared))
	owners := f.owner.addShop("/add", shopBot(3, f.private))
	plan := f.alice.addShop(fmt.Sprintf("/%d/plans/add", alices), model.ShopPlan{Name: "p", Days: 30, TotalGB: 10, Price: 1000, Enabled: true})
	customer := &model.ShopCustomer{BotId: alices, ChatId: 5}
	if err := database.GetDB().Create(customer).Error; err != nil {
		t.Fatal(err)
	}

	if got := f.alice.shops(); len(got) != 1 || got[0].Id != alices || got[0].OwnerName != "alice" || got[0].Token != "•••0001" {
		t.Errorf("alice sees %+v", got)
	}
	if got := f.owner.shops(); len(got) != 3 {
		t.Errorf("the main admin sees %d bots, want 3", len(got))
	}
	body := shopBot(9, f.shared)
	for _, bot := range []int{alices, owners} {
		for _, r := range routes {
			path := strings.NewReplacer(":id", fmt.Sprint(bot), ":item", fmt.Sprint(plan)).Replace(r.Path)
			assertDenied(t, r.Method+" "+path, f.bob.api(r.Method, path, body))
		}
	}
	if len(routes) < 20 {
		t.Fatalf("only %d routes were tried", len(routes))
	}
	for path, body := range map[string]any{
		fmt.Sprintf("/shop/bots/%d/plans/update/%d", bobs, plan):            model.ShopPlan{Name: "stolen", Days: 1, TotalGB: 1, Price: 1},
		fmt.Sprintf("/shop/bots/%d/customers/wallet/%d", bobs, customer.Id): shop.AdjustRequest{Amount: 1000},
	} {
		if reply := f.bob.api(http.MethodPost, path, body); reply.Success {
			t.Errorf("%s reached into another bot", path)
		}
	}
	f.bob.must(http.MethodPost, fmt.Sprintf("/shop/bots/%d/plans/del/%d", bobs, plan), nil)
	var plans []model.ShopPlan
	if err := json.Unmarshal(f.alice.must(http.MethodGet, fmt.Sprintf("/shop/bots/%d/plans", alices), nil).Obj, &plans); err != nil {
		t.Fatal(err)
	}
	if len(plans) != 1 || plans[0].Name != "p" {
		t.Errorf("alice's plans changed: %+v", plans)
	}

	assertDenied(t, "a bot on an inbound that is not lent", f.alice.api(http.MethodPost, "/shop/bots/add", shopBot(4, f.private)))
	assertDenied(t, "moving a bot to it", f.alice.api(http.MethodPost, fmt.Sprintf("/shop/bots/update/%d", alices), shopBot(1, f.private)))
	f.owner.must(http.MethodPost, fmt.Sprintf("/admins/update/%d", f.aliceID), panel.AdminRequest{Username: "alice", Permissions: []string{model.AdminPermClientCreate}, InboundIds: []int{f.shared}})
	alice := login(t, f.base, "alice", "alice-password")
	assertDenied(t, "shops without the permission", alice.api(http.MethodGet, "/shop/bots", nil))
}

func TestShopChangesAreLoggedWithoutSecrets(t *testing.T) {
	f := newAdminFixture(t)
	bot := shopBot(1, f.shared)
	id := f.alice.addShop("/add", bot)
	bot.Name, bot.Token, bot.ZarinpalKey, bot.ZarinpalCallback = "renamed", "•••0001", "merchant-secret", "https://shop.example.com/x"
	f.alice.must(http.MethodPost, fmt.Sprintf("/shop/bots/update/%d", id), bot)
	raw := f.owner.must(http.MethodGet, "/audit/list?pageSize=50", nil).Obj
	if strings.Contains(string(raw), "merchant-secret") || strings.Contains(string(raw), fmt.Sprintf("%035d", 1)) {
		t.Errorf("the activity log holds a secret: %s", raw)
	}
	var page service.AuditLogPage
	if err := json.Unmarshal(raw, &page); err != nil {
		t.Fatal(err)
	}
	for _, row := range page.Items {
		if row.Action != "POST /shop/bots/update/:id" {
			continue
		}
		for _, change := range row.Changes {
			if strings.HasSuffix(change.Path, "name") && row.Username == "alice" {
				if fmt.Sprint(change.Old, " ", change.New) != "shop-1 renamed" {
					t.Errorf("change %+v", change)
				}
				return
			}
		}
	}
	t.Errorf("the rename is not in the log: %s", raw)
}

func TestDeletedAdminsShopsCloseAndMoveToTheMainAdmin(t *testing.T) {
	f := newAdminFixture(t)
	bot := shopBot(1, f.shared)
	bot.Enabled = true
	id := f.alice.addShop("/add", bot)
	f.owner.must(http.MethodPost, fmt.Sprintf("/admins/del/%d", f.aliceID), nil)
	got := f.owner.shops()
	if len(got) != 1 || got[0].Id != id || got[0].OwnerId != 0 || got[0].Enabled {
		t.Errorf("shops after the delete: %+v", got)
	}
}
