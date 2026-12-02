package cli

import (
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"

	"github.com/Microck/wallapop-cli/internal/output"
	"github.com/Microck/wallapop-cli/internal/wallapop"
	"github.com/spf13/cobra"
)

type offerActionView wallapop.OfferAction

func (v offerActionView) Pretty(w io.Writer, color bool) {
	o := wallapop.OfferAction(v)
	if o.Amount != nil {
		fmt.Fprintf(w, "%s: offer set to %.2f %s (%s)\n", o.Offer, *o.Amount, o.Currency, strings.ToLower(o.Status))
		return
	}
	fmt.Fprintf(w, "%s: offer %s\n", o.Offer, strings.ToLower(o.Status))
}

// offerCmd is `offer`: answer an offer by its id, the one `chat show` prints
// as offer_id. It sits beside `chat offer`, which sends and declines by
// conversation. Registered in root.go.
func (a *App) offerCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "offer",
		Short: "Answer an offer by id: accept or counter",
		Long: `Answer an offer by its OFFER_ID (the offer_id on a message in 'chat show').
Each command changes the real offer at once, and Wallapop sends the other
side a message about it. Both fail with exit 2 when the offer is no longer
pending, and change nothing.`,
	}
	var currency string
	counter := &cobra.Command{
		Use: "counter OFFER_ID AMOUNT", Short: "Set a new price on an open offer", Args: cobra.ExactArgs(2),
		Long: `Set a new price on an open offer. AMOUNT is a positive decimal with at
most two fractional digits. Currency defaults to EUR. Pass --currency for
listings in another currency. The offer stays pending at the new price.`,
		RunE: func(cmd *cobra.Command, args []string) error {
			if !wallapop.ValidOfferID(args[0]) {
				return output.Usagef("OFFER_ID %q is not an offer id", args[0])
			}
			amount, err := strconv.ParseFloat(args[1], 64)
			if !offerAmountRE.MatchString(args[1]) || err != nil || math.IsInf(amount, 0) || amount <= 0 || amount > wallapop.MaxOfferAmount {
				return output.Usagef("AMOUNT must be a positive decimal with at most two fractional digits, up to %.2f", wallapop.MaxOfferAmount)
			}
			curr, err := wallapop.NormalizeCurrency(currency)
			if err != nil {
				return err
			}
			if err := a.requireSession(); err != nil {
				return err
			}
			res, err := a.Client.CounterOffer(cmd.Context(), args[0], amount, curr)
			if err != nil {
				return err
			}
			return a.Printer.Print(offerActionView(res))
		},
	}
	counter.Flags().StringVar(&currency, "currency", "EUR", "ISO 4217 currency code for AMOUNT")
	accept := &cobra.Command{
		Use: "accept OFFER_ID", Short: "Accept an offer", Args: cobra.ExactArgs(1),
		Long: `Accept an offer. When you are the buyer accepting a seller's counter,
Wallapop opens a 24 hour window to buy the item.`,
		RunE: func(cmd *cobra.Command, args []string) error {
			if !wallapop.ValidOfferID(args[0]) {
				return output.Usagef("OFFER_ID %q is not an offer id", args[0])
			}
			if err := a.requireSession(); err != nil {
				return err
			}
			res, err := a.Client.AcceptOffer(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			return a.Printer.Print(offerActionView(res))
		},
	}
	cmd.AddCommand(accept, counter)
	return cmd
}
