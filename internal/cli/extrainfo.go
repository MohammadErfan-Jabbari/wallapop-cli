package cli

import (
	"fmt"
	"io"
	"strconv"

	"github.com/Microck/wallapop-cli/internal/output"
	"github.com/Microck/wallapop-cli/internal/wallapop"
	"github.com/spf13/cobra"
)

type extraInfoView wallapop.ExtraInfo

func (v extraInfoView) Pretty(w io.Writer, color bool) {
	e := wallapop.ExtraInfo(v)
	rows := [][]string{{"user", e.User}}
	add := func(k, val string) {
		if val != "" {
			rows = append(rows, []string{k, val})
		}
	}
	num := func(f *float64) string {
		if f == nil {
			return ""
		}
		return strconv.FormatFloat(*f, 'f', -1, 64)
	}
	yesNo := func(b *bool) string {
		switch {
		case b == nil:
			return ""
		case *b:
			return "yes"
		}
		return "no"
	}
	add("response rate", e.ResponseRate)
	add("response time", e.ResponseTime)
	add("scoring stars", num(e.ScoringStars))
	add("rating", num(e.RatingAverage))
	add("activity", e.ActivityLevel)
	add("validation level", e.Validations.Level)
	add("email verified", yesNo(e.Validations.Email))
	add("mobile verified", yesNo(e.Validations.Mobile))
	add("kyc", yesNo(e.Validations.KYC))
	if len(e.Other) > 0 || len(e.Validations.Other) > 0 {
		add("unrecognized fields", fmt.Sprintf("%d (see --format json)", len(e.Other)+len(e.Validations.Other)))
	}
	output.Table(w, color, nil, rows)
}

// userExtraInfoCmd is `user extra-info`, registered under `user` by userCmd.
func (a *App) userExtraInfoCmd() *cobra.Command {
	return &cobra.Command{
		Use: "extra-info USER", Short: "Seller trust data: response rate, score, validations", Args: cobra.ExactArgs(1),
		Long: `Show what Wallapop's item page shows about a seller beyond the profile:
how fast they answer, their scoring stars, which account checks they passed
(email, mobile, identity) and their activity level. USER is a user hash, a
profile URL, or the web slug (name-12345678). A field Wallapop did not send
is left out, so a missing check never reads as a failed one.`,
		RunE: func(cmd *cobra.Command, args []string) error {
			hash, err := a.Client.ResolveUserHash(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			info, err := a.Client.UserExtraInfo(cmd.Context(), hash)
			if err != nil {
				return err
			}
			return a.Printer.Print(extraInfoView(info))
		},
	}
}
