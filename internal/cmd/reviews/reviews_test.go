package reviews

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/antiwork/gumroad-cli/internal/testutil"
)

func reviewsHandler(t *testing.T) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		testutil.JSON(t, w, map[string]any{
			"product_reviews": []map[string]any{
				{
					"id": "r1", "rating": 5, "message": "Great pack.\nWorth it.", "created_at": "2026-12-01T10:00:00Z",
					"purchase_id": "s1", "rater_name": "Ada",
					"response": map[string]any{"message": "Thanks!", "created_at": "2026-12-02T09:00:00Z"},
				},
				{
					"id": "r2", "rating": 3, "message": "Okay", "created_at": "2026-11-20T08:30:00Z",
					"purchase_id": "s2", "rater_name": "Grace", "response": nil,
				},
			},
		})
	}
}

func TestList_RequestsTheProductReviewsEndpoint(t *testing.T) {
	var gotPath string
	testutil.Setup(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		reviewsHandler(t)(w, r)
	})

	cmd := testutil.Command(newListCmd(), testutil.PlainOutput())
	cmd.SetArgs([]string{"--product", "p1"})
	testutil.CaptureStdout(func() { testutil.MustExecute(t, cmd) })

	if gotPath != "/products/p1/reviews" {
		t.Fatalf("path = %q, want /products/p1/reviews", gotPath)
	}
}

func TestList_PlainPrintsOneRowPerReview(t *testing.T) {
	testutil.Setup(t, reviewsHandler(t))

	cmd := testutil.Command(newListCmd(), testutil.PlainOutput())
	cmd.SetArgs([]string{"--product", "p1"})
	out := testutil.CaptureStdout(func() { testutil.MustExecute(t, cmd) })

	want := "r1\t5/5\tAda\t2026-12-01T10:00:00Z\tGreat pack. Worth it.\tyes\n" +
		"r2\t3/5\tGrace\t2026-11-20T08:30:00Z\tOkay\tno\n"
	if out != want {
		t.Fatalf("plain output = %q, want %q", out, want)
	}
}

func TestList_TableShowsRatingAndReply(t *testing.T) {
	testutil.Setup(t, reviewsHandler(t))

	cmd := testutil.Command(newListCmd(), testutil.NoColor(true))
	cmd.SetArgs([]string{"--product", "p1"})
	out := testutil.CaptureStdout(func() { testutil.MustExecute(t, cmd) })

	for _, want := range []string{"RATING", "REPLIED", "5/5", "Ada", "3/5", "Grace"} {
		if !strings.Contains(out, want) {
			t.Errorf("table missing %q: %q", want, out)
		}
	}
}

func TestList_JSONKeepsEveryAPIField(t *testing.T) {
	testutil.Setup(t, reviewsHandler(t))

	cmd := testutil.Command(newListCmd(), testutil.JSONOutput())
	cmd.SetArgs([]string{"--product", "p1"})
	out := testutil.CaptureStdout(func() { testutil.MustExecute(t, cmd) })

	var resp struct {
		Reviews []map[string]any `json:"product_reviews"`
	}
	if err := json.Unmarshal([]byte(out), &resp); err != nil {
		t.Fatalf("not valid JSON: %v\n%s", err, out)
	}
	if len(resp.Reviews) != 2 || resp.Reviews[0]["purchase_id"] != "s1" {
		t.Fatalf("reviews = %v, want both reviews with their purchase_id", resp.Reviews)
	}
}

func TestList_PageKeyIsSentAndNextPageIsHinted(t *testing.T) {
	var query url.Values
	testutil.Setup(t, func(w http.ResponseWriter, r *http.Request) {
		query = r.URL.Query()
		testutil.JSON(t, w, map[string]any{
			"product_reviews": []map[string]any{{"id": "r3", "rating": 4, "message": "Nice"}},
			"next_page_key":   "cursor_3",
		})
	})

	cmd := testutil.Command(newListCmd(), testutil.Quiet(false))
	cmd.SetArgs([]string{"--product", "p1", "--page-key", "cursor_2"})
	out := testutil.CaptureStdout(func() { testutil.MustExecute(t, cmd) })

	if query.Get("page_key") != "cursor_2" {
		t.Fatalf("page_key = %q, want cursor_2", query.Get("page_key"))
	}
	if !strings.Contains(out, "More results available: gumroad reviews list --product p1 --page-key cursor_3") {
		t.Fatalf("missing pagination hint: %q", out)
	}
}

func TestList_AllFollowsEveryPage(t *testing.T) {
	var queries []url.Values
	testutil.Setup(t, func(w http.ResponseWriter, r *http.Request) {
		queries = append(queries, r.URL.Query())
		switch r.URL.Query().Get("page_key") {
		case "":
			testutil.JSON(t, w, map[string]any{
				"product_reviews": []map[string]any{{"id": "r1", "rating": 5, "rater_name": "Ada"}},
				"next_page_key":   "cursor_2",
			})
		case "cursor_2":
			testutil.JSON(t, w, map[string]any{
				"product_reviews": []map[string]any{{"id": "r2", "rating": 2, "rater_name": "Grace"}},
			})
		default:
			t.Fatalf("unexpected page_key %q", r.URL.Query().Get("page_key"))
		}
	})

	cmd := testutil.Command(newListCmd(), testutil.JSONOutput())
	cmd.SetArgs([]string{"--product", "p1", "--all"})
	out := testutil.CaptureStdout(func() { testutil.MustExecute(t, cmd) })

	if len(queries) != 2 || queries[1].Get("page_key") != "cursor_2" {
		t.Fatalf("queries = %v, want a second request with page_key cursor_2", queries)
	}
	var resp struct {
		Reviews []map[string]any `json:"product_reviews"`
	}
	if err := json.Unmarshal([]byte(out), &resp); err != nil {
		t.Fatalf("not valid JSON: %v\n%s", err, out)
	}
	if len(resp.Reviews) != 2 || resp.Reviews[0]["id"] != "r1" || resp.Reviews[1]["id"] != "r2" {
		t.Fatalf("reviews = %v, want r1 then r2", resp.Reviews)
	}
}

func TestList_EmptyProductSaysSo(t *testing.T) {
	testutil.Setup(t, func(w http.ResponseWriter, r *http.Request) {
		testutil.JSON(t, w, map[string]any{"product_reviews": []map[string]any{}})
	})

	cmd := testutil.Command(newListCmd(), testutil.Quiet(false))
	cmd.SetArgs([]string{"--product", "p1"})
	out := testutil.CaptureStdout(func() { testutil.MustExecute(t, cmd) })

	if !strings.Contains(out, "No reviews found.") {
		t.Fatalf("expected empty message: %q", out)
	}
}

func TestList_ProductIsRequired(t *testing.T) {
	testutil.Setup(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("reached the API without --product")
	})

	cmd := newListCmd()
	cmd.SetArgs([]string{})
	err := cmd.Execute()
	if err == nil || !strings.Contains(err.Error(), "--product") {
		t.Fatalf("err = %v, want a missing --product error", err)
	}
}

func TestList_AllAndPageKeyCannotBeCombined(t *testing.T) {
	cmd := newListCmd()
	cmd.SetArgs([]string{"--product", "p1", "--all", "--page-key", "cursor_2"})
	if err := cmd.Execute(); err == nil {
		t.Fatal("expected an error for --all with --page-key")
	}
}
