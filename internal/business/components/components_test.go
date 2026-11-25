package bizcomponents_test

import (
	"testing"

	"github.com/egoist/mygo/ui"

	bizcomponents "mygo-pilot/internal/business/components"
)

func TestFacadeApprovalNeverConfirmsOnDisabledOrReject(t *testing.T) {
	var allow, reject int
	busy := false
	tt := ui.NewTester(func(c *ui.Context) {
		bizcomponents.Approval(c, bizcomponents.ApprovalProps{
			Model:     bizcomponents.ApprovalModel{Kind: bizcomponents.ApprovalKindQuestion, Title: "Choose", ConfirmLabel: "Submit answer", RejectLabel: "Cancel answer", Busy: busy, CanConfirm: false},
			OnConfirm: func() { allow++ }, OnReject: func() { reject++; busy = true },
		})
	}, 400, 260)
	tt.Frame()
	_ = tt.Click("Submit answer")
	if err := tt.Click("Cancel answer"); err != nil {
		t.Fatal(err)
	}
	_ = tt.Click("Cancel answer")
	if allow != 0 || reject != 1 {
		t.Fatalf("confirm=%d reject=%d", allow, reject)
	}
}
