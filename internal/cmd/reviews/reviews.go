package reviews

import (
	"github.com/spf13/cobra"
)

func NewReviewsCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "reviews",
		Short: "View product reviews",
		Long:  "View the reviews buyers left on your products, as shown on each product's public page.",
		Example: `  gumroad reviews list --product <id>
  gumroad reviews list --product <id> --all --json`,
	}

	cmd.AddCommand(newListCmd())

	return cmd
}
