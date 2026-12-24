//go:build test

package repository_test

import (
	"fmt"
	"strings"
	"testing"

	"windshift/internal/services"
	"windshift/internal/testutils"
)

func TestAdminUserPaginationBoundsDatabaseRead(t *testing.T) {
	db := testutils.CreateTestDB(t, true)
	if _, err := db.Exec("DELETE FROM users"); err != nil {
		t.Fatal(err)
	}
	counted := testutils.CountQueries(db.Database)
	svc := services.NewUserReadService(counted)
	users, total, err := svc.ListAdmin(services.PaginationParams{Limit: 2})
	if err != nil || total != 0 || len(users) != 0 || users == nil {
		t.Fatalf("empty: users=%v total=%d err=%v", users, total, err)
	}
	ids := make([]int, 7)
	for i := range ids {
		ids[i] = testutils.InsertID(t, db.Database, `INSERT INTO users (username, email, first_name, last_name, is_active) VALUES (?, ?, 'Same', 'Name', ?)`, fmt.Sprintf("user%d", i), fmt.Sprintf("user%d@example.com", i), i%2 == 0)
	}
	for _, offset := range []int{0, 2, 6, 7, 100, -1} {
		t.Run(fmt.Sprint(offset), func(t *testing.T) {
			counted.ResetQueries()
			users, total, err := svc.ListAdmin(services.PaginationParams{Limit: 2, Offset: offset})
			if err != nil || total != 7 || users == nil {
				t.Fatalf("total=%d users=%v err=%v", total, users, err)
			}
			start := max(0, min(offset, 7))
			want := ids[start:min(start+2, 7)]
			if len(users) != len(want) {
				t.Fatalf("users=%v want=%v", users, want)
			}
			for i, user := range users {
				if user.ID != want[i] || user.IsActive != ((start+i)%2 == 0) || user.FullName != "Same Name" {
					t.Fatalf("user=%+v", user)
				}
			}
			for _, query := range counted.QueryTexts() {
				if strings.Contains(query, "LEFT JOIN users") && !strings.Contains(strings.ToUpper(query), "LIMIT") {
					t.Errorf("page materializes entire directory: %s", query)
				}
			}
			t.Logf("directory=7 page=2 offset=%d reads=%d materialized=%d", offset, counted.Queries(), len(users))
		})
	}
}
