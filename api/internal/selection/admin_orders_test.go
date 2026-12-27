package selection

import "testing"

func TestAdminWhereSearchUsesThreePlaceholders(t *testing.T) {
	sql, args := adminWhere(AdminListQuery{Search: "ord"})
	if len(args) != 3 {
		t.Fatalf("args %d", len(args))
	}
	if sql == "" || args[0] != "%ord%" {
		t.Fatalf("sql/args %#v %v", sql, args)
	}
}

func TestCommittedStatusNeverClearsOnBackwardMove(t *testing.T) {
	if !CommittedStatus("delivered") || CommittedStatus("selected") {
		t.Fatal("commitment boundary")
	}
}