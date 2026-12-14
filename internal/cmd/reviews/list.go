package reviews

import (
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"strings"

	"github.com/antiwork/gumroad-cli/internal/cmdutil"
	"github.com/antiwork/gumroad-cli/internal/config"
	"github.com/antiwork/gumroad-cli/internal/output"
	"github.com/spf13/cobra"
)

type reviewResponse struct {
	Message string `json:"message"`
}

type reviewListItem struct {
	ID        string          `json:"id"`
	Rating    int             `json:"rating"`
	Message   string          `json:"message"`
	CreatedAt string          `json:"created_at"`
	RaterName string          `json:"rater_name"`
	Response  *reviewResponse `json:"response"`
}

type reviewListResponse struct {
	Reviews     []reviewListItem
	RawReviews  []json.RawMessage
	NextPageKey string
}

func (resp *reviewListResponse) UnmarshalJSON(data []byte) error {
	var raw struct {
		Reviews     []json.RawMessage `json:"product_reviews"`
		NextPageKey string            `json:"next_page_key,omitempty"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}

	items := make([]reviewListItem, 0, len(raw.Reviews))
	for _, data := range raw.Reviews {
		var item reviewListItem
		if err := json.Unmarshal(data, &item); err != nil {
			return err
		}
		items = append(items, item)
	}

	resp.Reviews = items
	resp.RawReviews = raw.Reviews
	resp.NextPageKey = raw.NextPageKey
	return nil
}

func newListCmd() *cobra.Command {
	var product, pageKey string
	var all bool

	cmd := &cobra.Command{
		Use:   "list",
		Short: "List reviews for a product",
		Long:  "List the reviews shown on a product's public page, newest first, with the date each was written and your reply if you left one.",
		Args:  cmdutil.ExactArgs(0),
		Example: `  gumroad reviews list --product <id>
  gumroad reviews list --product <id> --all --json`,
		RunE: func(c *cobra.Command, args []string) error {
			opts := cmdutil.OptionsFrom(c)
			if product == "" {
				return cmdutil.MissingFlagError(c, "--product")
			}

			params := url.Values{}
			if pageKey != "" {
				params.Set("page_key", pageKey)
			}
			if all {
				return streamReviewListAll(opts, product, params)
			}

			return cmdutil.RunRequestDecoded[reviewListResponse](opts, "Fetching reviews...", "GET", reviewsPath(product), params, func(resp reviewListResponse) error {
				return renderReviewList(opts, product, resp)
			})
		},
	}

	cmd.Flags().StringVar(&product, "product", "", "Product ID (required)")
	cmd.Flags().StringVar(&pageKey, "page-key", "", "Pagination cursor")
	cmd.Flags().BoolVar(&all, "all", false, "Fetch all pages")
	cmd.MarkFlagsMutuallyExclusive("all", "page-key")

	return cmd
}

func reviewsPath(product string) string {
	return cmdutil.JoinPath("products", product, "reviews")
}

func renderReviewList(opts cmdutil.Options, product string, resp reviewListResponse) error {
	if len(resp.Reviews) == 0 {
		return renderEmptyReviewList(opts, product, resp.NextPageKey)
	}

	if opts.PlainOutput {
		return writeReviewsPlain(opts.Out(), resp.Reviews)
	}

	style := opts.Style()
	return output.WithPager(opts.Out(), opts.Err(), func(w io.Writer) error {
		if err := writeReviewsTable(w, style, resp.Reviews); err != nil {
			return err
		}
		if resp.NextPageKey != "" && !opts.Quiet {
			return output.Writeln(w, style.Dim("\nMore results available: "+reviewPaginationHint(product, resp.NextPageKey)))
		}
		return nil
	})
}

func renderEmptyReviewList(opts cmdutil.Options, product, nextPageKey string) error {
	if nextPageKey == "" || opts.PlainOutput || opts.Quiet {
		return cmdutil.PrintInfo(opts, "No reviews found.")
	}

	style := opts.Style()
	return output.WithPager(opts.Out(), opts.Err(), func(w io.Writer) error {
		if err := output.Writeln(w, "No reviews found on this page."); err != nil {
			return err
		}
		return output.Writeln(w, style.Dim("More results available: "+reviewPaginationHint(product, nextPageKey)))
	})
}

func reviewPaginationHint(product, nextPageKey string) string {
	return cmdutil.ReplayCommand("gumroad reviews list",
		cmdutil.CommandArg{Flag: "--product", Value: product},
		cmdutil.CommandArg{Flag: "--page-key", Value: nextPageKey},
	)
}

func streamReviewListAll(opts cmdutil.Options, product string, params url.Values) error {
	token, err := config.Token()
	if err != nil {
		return err
	}

	sp := output.NewSpinnerTo("Fetching reviews...", opts.Err())
	if cmdutil.ShouldShowSpinner(opts) {
		sp.Start()
	}
	defer sp.Stop()

	client := cmdutil.NewAPIClient(opts, token)
	style := opts.Style()
	walkPages := func(visit cmdutil.PageVisitor[reviewListResponse]) error {
		return cmdutil.WalkPagesWithDelay[reviewListResponse](opts.Context, opts.PageDelay, client, reviewsPath(product), params, func(page reviewListResponse) string {
			return page.NextPageKey
		}, visit)
	}

	return cmdutil.StreamPaginatedPages(opts, cmdutil.PaginatedPageOutputConfig[reviewListResponse]{
		JSONKey:      "product_reviews",
		EmptyMessage: "No reviews found.",
		Walk:         walkPages,
		HasItems: func(page reviewListResponse) bool {
			return len(page.Reviews) > 0
		},
		WriteItems: func(page reviewListResponse, writeItem func(any) error) error {
			for _, item := range page.RawReviews {
				if err := writeItem(item); err != nil {
					return err
				}
			}
			return nil
		},
		WritePlainPage: func(w io.Writer, page reviewListResponse) error {
			return writeReviewsPlain(w, page.Reviews)
		},
		WriteTablePage: func(w io.Writer, page reviewListResponse) error {
			return writeReviewsTable(w, style, page.Reviews)
		},
	})
}

func writeReviewsPlain(w io.Writer, items []reviewListItem) error {
	var rows [][]string
	for _, r := range items {
		rows = append(rows, []string{
			r.ID,
			formatRating(r.Rating),
			r.RaterName,
			r.CreatedAt,
			oneLine(r.Message),
			formatReplied(r.Response),
		})
	}
	return output.PrintPlain(w, rows)
}

func writeReviewsTable(w io.Writer, style output.Styler, items []reviewListItem) error {
	tbl := output.NewStyledTable(style, "ID", "RATING", "REVIEWER", "DATE", "MESSAGE", "REPLIED")
	for _, r := range items {
		tbl.AddRow(
			r.ID,
			formatRating(r.Rating),
			r.RaterName,
			r.CreatedAt,
			oneLine(r.Message),
			formatReplied(r.Response),
		)
	}
	return tbl.Render(w)
}

func formatRating(rating int) string {
	return fmt.Sprintf("%d/5", rating)
}

func formatReplied(response *reviewResponse) string {
	if response != nil {
		return "yes"
	}
	return "no"
}

func oneLine(message string) string {
	return strings.Join(strings.Fields(message), " ")
}
