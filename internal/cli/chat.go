package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/spf13/cobra"

	"github.com/Microck/wallapop-cli/internal/output"
	"github.com/Microck/wallapop-cli/internal/wallapop"
)

func (a *App) chatCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "chat",
		Short: "Read and send Wallapop messages",
		Long: `Read and send Wallapop messages.

CONV is a conversation hash, a unique prefix of one, or the hash of an item you
already have a conversation about.

Examples:
  wallapop chat list --unread --format pretty
  wallapop chat show 8f1c2 --format pretty
  wallapop chat send 8f1c2 "Sigue disponible?"
  wallapop chat start k2j3h4g5f6d7 "Hola, lo recogería hoy"
  echo "Te lo dejo en 200" | wallapop chat send 8f1c2 -
  wallapop chat open 8f1c2`,
	}
	cmd.AddCommand(a.chatListCmd(), a.chatShowCmd(), a.chatSendCmd(), a.chatStartCmd(), a.chatOpenCmd(), a.chatArchiveCmd(), a.chatOfferCmd())
	return cmd
}

const maxResolvePages = 10

// resolveConversation finds a conversation by hash, prefix or item hash. Full
// hashes are tried directly first; everything else scans active inbox pages
// (and archived pages when active yields no match) so cross-page prefix
// collisions and archived conversations are handled cleanly.
func (a *App) resolveConversation(ctx context.Context, ref string) (wallapop.Conversation, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return wallapop.Conversation{}, output.Usagef("CONV cannot be empty")
	}
	if wallapop.IsHash(ref) {
		conv, err := a.Client.Conversation(ctx, ref)
		if err == nil {
			return conv, nil
		}
		var e *wallapop.Error
		if !errors.As(err, &e) || e.Kind != wallapop.KindNotFound {
			return wallapop.Conversation{}, err
		}
	}
	matches, err := a.scanInbox(ctx, false, ref)
	if err != nil {
		return wallapop.Conversation{}, err
	}
	if len(matches) == 0 {
		matches, err = a.scanInbox(ctx, true, ref)
		if err != nil {
			return wallapop.Conversation{}, err
		}
	}
	switch len(matches) {
	case 0:
		return wallapop.Conversation{}, wallapop.NotFound("no conversation matches %q. See `wallapop chat list`", ref)
	case 1:
		return a.Client.Conversation(ctx, matches[0].Hash)
	}
	hashes := make([]string, 0, len(matches))
	for _, m := range matches {
		hashes = append(hashes, m.Hash)
	}
	return wallapop.Conversation{}, output.Usagef("%q matches several conversations: %s", ref, strings.Join(hashes, ", "))
}

func (a *App) scanInbox(ctx context.Context, archived bool, ref string) ([]wallapop.Conversation, error) {
	var matches []wallapop.Conversation
	seen := make(map[string]bool)
	seenPages := make(map[string]bool)
	from := ""
	for page := 0; page < maxResolvePages; page++ {
		inbox, err := a.Client.Inbox(ctx, archived, 30, 1, from)
		if err != nil {
			return nil, err
		}
		for _, c := range inbox.Conversations {
			if seen[c.Hash] {
				continue
			}
			if strings.HasPrefix(c.Hash, ref) || c.Item.Hash == ref {
				seen[c.Hash] = true
				matches = append(matches, c)
			}
		}
		if inbox.NextFrom == "" || seenPages[inbox.NextFrom] {
			break
		}
		seenPages[inbox.NextFrom] = true
		from = inbox.NextFrom
	}
	return matches, nil
}

type inboxView wallapop.Inbox

func (v inboxView) Pretty(w io.Writer, color bool) {
	rows := make([][]string, 0, len(v.Conversations))
	for _, c := range v.Conversations {
		last, when := "", ""
		if n := len(c.Messages); n > 0 {
			m := c.Messages[n-1]
			last = messageText(m)
			if m.Offer == nil {
				last = output.Truncate(last, 40)
			}
			if m.FromSelf {
				last = "me: " + last
			}
			when = relTime(m.At)
		}
		unread := ""
		if c.Unread > 0 {
			unread = fmt.Sprintf("%d", c.Unread)
		}
		rows = append(rows, []string{c.Hash, unread, output.Truncate(c.WithUser.Name, 16), output.Truncate(c.Item.Title, 28), fmt.Sprintf("%.0f", c.Item.Price), last, output.Dim(when, color)})
	}
	output.Table(w, color, []string{"CONV", "NEW", "WITH", "ITEM", "PRICE", "LAST", "WHEN"}, rows)
}

func relTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	d := time.Since(t)
	switch {
	case d < time.Minute:
		return "now"
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh", int(d.Hours()))
	case d < 30*24*time.Hour:
		return fmt.Sprintf("%dd", int(d.Hours()/24))
	}
	return t.Format("2006-01-02")
}

func (a *App) chatListCmd() *cobra.Command {
	var unread, archived, hydrateOffers bool
	var limit int
	cmd := &cobra.Command{
		Use: "list", Short: "List conversations, most recent first", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := a.requireSession(); err != nil {
				return err
			}
			inbox, err := a.Client.Inbox(cmd.Context(), archived, limit, 1, "")
			if err != nil {
				return err
			}
			if unread {
				kept := inbox.Conversations[:0]
				for _, c := range inbox.Conversations {
					if c.Unread > 0 {
						kept = append(kept, c)
					}
				}
				inbox.Conversations = kept
			}
			if hydrateOffers {
				a.Client.HydrateConversationOffers(cmd.Context(), inbox.Conversations)
			}
			return a.Printer.Print(inboxView(inbox))
		},
	}
	cmd.Flags().BoolVar(&unread, "unread", false, "only conversations with unread messages")
	cmd.Flags().BoolVar(&archived, "archived", false, "list archived conversations instead")
	cmd.Flags().IntVar(&limit, "limit", 30, "how many conversations")
	cmd.Flags().BoolVar(&hydrateOffers, "hydrate-offers", false, "fetch offer status cards via the delivery endpoint")
	return cmd
}

type convView wallapop.Conversation

func (v convView) Pretty(w io.Writer, color bool) {
	c := wallapop.Conversation(v)
	fmt.Fprintf(w, "%s  with %s  about %s (%.0f %s)\n", c.Hash, c.WithUser.Name, c.Item.Title, c.Item.Price, c.Item.Currency)
	if c.Item.URL != "" {
		fmt.Fprintln(w, output.Dim(c.Item.URL, color))
	}
	fmt.Fprintln(w)
	for _, m := range c.Messages {
		printMessage(w, color, m, c.WithUser.Name)
	}
}

func printMessage(w io.Writer, color bool, m wallapop.Message, other string) {
	who := other
	if m.FromSelf {
		who = "me"
	}
	if m.Type == "server-message" {
		who = "wallapop"
	}
	fmt.Fprintf(w, "%s %s: %s\n", output.Dim(m.At.Local().Format("01-02 15:04"), color), who, messageText(m))
}

func messageText(m wallapop.Message) string {
	if m.Offer != nil {
		return fmt.Sprintf("offer %.2f %s (%s)", m.Offer.Amount, m.Offer.Currency, strings.ToLower(m.Offer.Status))
	}
	if m.OfferID != "" {
		if m.OfferError != "" {
			return fmt.Sprintf("%s [offer %s: details unavailable]", m.Text, m.OfferID)
		}
		if m.Text != "" {
			return fmt.Sprintf("%s [offer %s]", m.Text, m.OfferID)
		}
		return fmt.Sprintf("[offer %s]", m.OfferID)
	}
	if m.Type != "" && m.Type != "text" && m.Type != "server-message" && m.Kind == "" {
		return fmt.Sprintf("[%s] %s", m.Type, m.Text)
	}
	if m.Text == "" {
		return fmt.Sprintf("[%s] %s", m.Type, m.Payload)
	}
	return m.Text
}

func (a *App) chatShowCmd() *cobra.Command {
	var limit int
	var noMarkRead, hydrateOffers bool
	cmd := &cobra.Command{
		Use: "show CONV", Short: "Show a conversation's messages, oldest first", Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if limit < 0 {
				return output.Usagef("--limit must be 0 or greater")
			}
			if err := a.requireSession(); err != nil {
				return err
			}
			ctx := cmd.Context()
			conv, err := a.resolveConversation(ctx, args[0])
			if err != nil {
				return err
			}
			// The BFF embeds the newest 30; page backwards until limit is met.
			from := conv.NextFrom
			seenPages := make(map[string]bool)
			for len(conv.Messages) < limit && from != "" && !seenPages[from] {
				seenPages[from] = true
				older, next, err := a.Client.OlderMessages(ctx, conv.Hash, from, 30)
				if err != nil {
					return err
				}
				if len(older) == 0 {
					break
				}
				conv.Messages = append(older, conv.Messages...)
				from = next
			}
			// Mark read before truncating to --limit so --limit 0 or --limit 1
			// (when the newest message is FromSelf) still sees unread peer messages.
			if conv.Unread > 0 && !noMarkRead {
				if err := a.markRead(ctx, conv); err != nil {
					fmt.Fprintf(a.Stderr, "wallapop: could not mark as read: %v\n", err)
				}
			}
			if len(conv.Messages) > limit {
				conv.Messages = conv.Messages[len(conv.Messages)-limit:]
			}
			if hydrateOffers {
				a.Client.HydrateOffers(ctx, conv.Messages)
			}
			return a.Printer.Print(convView(conv))
		},
	}
	cmd.Flags().IntVar(&limit, "limit", 30, "how many messages to show")
	cmd.Flags().BoolVar(&noMarkRead, "no-mark-read", false, "do not mark the conversation as read")
	cmd.Flags().BoolVar(&hydrateOffers, "hydrate-offers", false, "fetch offer status cards via the delivery endpoint")
	return cmd
}

func (a *App) chat(ctx context.Context) (*wallapop.Chat, error) {
	hash, err := a.userHash(ctx)
	if err != nil {
		return nil, err
	}
	return a.Client.NewChat(ctx, hash)
}

func (a *App) markRead(ctx context.Context, conv wallapop.Conversation) error {
	ch, err := a.chat(ctx)
	if err != nil {
		return err
	}
	return ch.MarkRead(ctx, conv)
}

type sentView struct {
	Conversation string `json:"conversation"`
	MessageID    string `json:"message_id"`
	Text         string `json:"text"`
	To           string `json:"to"`
}

func (s sentView) Pretty(w io.Writer, color bool) {
	fmt.Fprintf(w, "sent to %s in %s\n", s.To, s.Conversation)
}

func (a *App) chatSendCmd() *cobra.Command {
	return &cobra.Command{
		Use: "send CONV TEXT", Short: "Send a message into an existing conversation (TEXT - reads stdin)", Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := a.requireSession(); err != nil {
				return err
			}
			text, err := a.readArgOrStdin(args[1])
			if err != nil {
				return err
			}
			if strings.TrimSpace(text) == "" {
				return output.Usagef("message text cannot be empty")
			}
			ctx := cmd.Context()
			conv, err := a.resolveConversation(ctx, args[0])
			if err != nil {
				return err
			}
			ch, err := a.chat(ctx)
			if err != nil {
				return err
			}
			id, err := ch.Send(ctx, conv, text)
			if err != nil {
				return err
			}
			return a.Printer.Print(sentView{Conversation: conv.Hash, MessageID: id, Text: text, To: conv.WithUser.Name})
		},
	}
}

func (a *App) chatStartCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "start ITEM TEXT",
		Short: "Message an item's seller, opening the conversation if needed",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := a.requireSession(); err != nil {
				return err
			}
			text, err := a.readArgOrStdin(args[1])
			if err != nil {
				return err
			}
			if strings.TrimSpace(text) == "" {
				return output.Usagef("message text cannot be empty")
			}
			ctx := cmd.Context()
			itemHash, err := a.Client.ResolveItemHash(ctx, args[0])
			if err != nil {
				return err
			}
			// Reuse an existing conversation about this item rather than opening a second one.
			conv, err := a.resolveConversation(ctx, itemHash)
			if err != nil {
				var e *wallapop.Error
				if !errors.As(err, &e) || e.Kind != wallapop.KindNotFound {
					return err
				}
				created, err := a.Client.CreateConversation(ctx, itemHash)
				if err != nil {
					return err
				}
				conv, err = a.Client.Conversation(ctx, created.Hash)
				if err != nil {
					return err
				}
			}
			ch, err := a.chat(ctx)
			if err != nil {
				return err
			}
			id, err := ch.Send(ctx, conv, text)
			if err != nil {
				return err
			}
			return a.Printer.Print(sentView{Conversation: conv.Hash, MessageID: id, Text: text, To: conv.WithUser.Name})
		},
	}
}

func stdinEmpty(r io.Reader) bool {
	if r == nil {
		return true
	}
	if lr, ok := r.(interface{ Len() int }); ok {
		return lr.Len() == 0
	}
	if f, ok := r.(*os.File); ok {
		fi, err := f.Stat()
		if err != nil {
			return false
		}
		if fi.Mode().IsRegular() && fi.Size() == 0 {
			return true
		}
		if devNull, err := os.Stat(os.DevNull); err == nil && os.SameFile(fi, devNull) {
			return true
		}
	}
	return false
}

func (a *App) chatOpenCmd() *cobra.Command {
	var hydrateOffers, noMarkRead bool
	cmd := &cobra.Command{
		Use:   "open CONV",
		Short: "Line-mode chat: streams incoming messages, sends what you type",
		Long: `Line-mode chat for one conversation. Prints the recent history, then streams
incoming messages while each line you type is sent. /quit or Ctrl-D exits.
With --format jsonl, incoming messages are printed as JSON objects instead.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if cmd.Flags().Changed("format") && a.Printer.Format != output.Pretty && a.Printer.Format != output.JSONL {
				return output.Usagef("chat open streams live messages and supports only --format pretty or --format jsonl")
			}
			if stdinEmpty(a.Stdin) {
				return output.Usagef("chat open needs an open stdin stream (use `wallapop chat show` for one-shot reads)")
			}
			if err := a.requireSession(); err != nil {
				return err
			}
			lines := make(chan string, 1)
			stdinEOF := make(chan struct{})
			go func() {
				sc := bufio.NewScanner(a.Stdin)
				readAny := false
				for sc.Scan() {
					readAny = true
					lines <- sc.Text()
				}
				if !readAny {
					close(stdinEOF)
				}
				close(lines)
			}()
			ctx, cancel := context.WithCancel(cmd.Context())
			defer cancel()
			conv, err := a.resolveConversation(ctx, args[0])
			if err != nil {
				return err
			}
			ch, err := a.chat(ctx)
			if err != nil {
				return err
			}
			select {
			case <-stdinEOF:
				return output.Usagef("chat open needs an open stdin stream (use `wallapop chat show` for one-shot reads)")
			default:
			}
			jsonl := a.Printer.Format == output.JSONL
			if !jsonl {
				if hydrateOffers {
					a.Client.HydrateOffers(ctx, conv.Messages)
				}
				convView(conv).Pretty(a.Stdout, a.Printer.Color)
				fmt.Fprintln(a.Stderr, output.Dim("type a message and press enter; /quit to leave", a.Printer.Color))
			}
			if conv.Unread > 0 && !noMarkRead {
				if err := ch.MarkRead(ctx, conv); err != nil {
					fmt.Fprintf(a.Stderr, "wallapop: could not mark as read: %v\n", err)
				}
			}
			// Receipts go to a worker rather than the receive loop. Subscribe
			// calls the callback serially, so a slow message-action POST would
			// hold up this message and every one queued behind it. A receipt
			// is worth less than the stream, so a full queue drops it.
			receipts := make(chan wallapop.Incoming, 32)
			// Receipts outlive ctx: a message already on screen should stop
			// showing as merely "received" even if the reader quits a moment
			// later. The whole drain shares one budget, so a dead endpoint
			// cannot turn /quit into a minute of waiting.
			receiptCtx, stopReceipts := context.WithCancel(context.WithoutCancel(ctx))
			defer stopReceipts()
			var receiptsDone sync.WaitGroup
			receiptsDone.Add(1)
			go func() {
				defer receiptsDone.Done()
				// Ranging until close means the producer decides when there is
				// nothing more to acknowledge, so shutdown cannot race a
				// message that has been printed but not yet enqueued.
				for in := range receipts {
					_ = ch.MarkSeen(receiptCtx, in.Channel, in.TimeToken)
				}
			}()
			subErr := make(chan error, 1)
			go func() {
				err := ch.Subscribe(ctx, func(in wallapop.Incoming) {
					if in.Conversation != conv.Hash || in.FromSelf {
						return
					}
					if hydrateOffers {
						messages := []wallapop.Message{in.Message}
						a.Client.HydrateOffers(ctx, messages)
						in.Message = messages[0]
					}
					if jsonl {
						_ = a.Printer.Print(in.Message)
					} else {
						printMessage(a.Stdout, a.Printer.Color, in.Message, conv.WithUser.Name)
					}
					// The open-time receipt only covered what was already
					// there. Acknowledge this one too, the way opening the
					// conversation does, or the sender watches "received" for
					// the life of the session.
					if !noMarkRead {
						select {
						case receipts <- in:
						default:
						}
					}
				})
				// Subscribe has returned, so no further sends are possible and
				// the worker can be told the queue is final.
				close(receipts)
				subErr <- err
			}()
			// Stop the subscriber first, then let the worker finish what it
			// was handed. Registered after the goroutines so it runs before
			// the ctx cancel above.
			defer func() {
				cancel()
				// The budget starts before joining the subscriber, not after.
				// A receipt refreshing the token holds ch.mu on a context ctx
				// cannot cancel, and the subscriber can be blocked behind it,
				// so waiting first would put that whole request ahead of the
				// deadline meant to bound it.
				stop := time.AfterFunc(5*time.Second, stopReceipts)
				<-subErr
				receiptsDone.Wait()
				stop.Stop()
			}()
			for {
				select {
				case err := <-subErr:
					// The drain below reads this channel too; put it back so
					// shutdown does not block on an already-consumed value.
					subErr <- err
					if ctx.Err() != nil {
						return nil
					}
					return err
				case line, ok := <-lines:
					if !ok || strings.TrimSpace(line) == "/quit" {
						return nil
					}
					text := strings.TrimSpace(line)
					if text == "" {
						continue
					}
					if _, err := ch.Send(ctx, conv, text); err != nil {
						fmt.Fprintf(a.Stderr, "wallapop: send failed: %v\n", err)
						continue
					}
					if !jsonl {
						printMessage(a.Stdout, a.Printer.Color, wallapop.Message{FromSelf: true, Text: text, At: time.Now()}, conv.WithUser.Name)
					}
				}
			}
		},
	}
	cmd.Flags().BoolVar(&hydrateOffers, "hydrate-offers", false, "fetch offer status cards via the delivery endpoint")
	cmd.Flags().BoolVar(&noMarkRead, "no-mark-read", false, "do not mark the conversation or incoming messages as read")
	return cmd
}

func (a *App) chatArchiveCmd() *cobra.Command {
	var undo bool
	cmd := &cobra.Command{
		Use: "archive CONV", Short: "Archive a conversation (or --undo)", Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := a.requireSession(); err != nil {
				return err
			}
			ctx := cmd.Context()
			conv, err := a.resolveConversation(ctx, args[0])
			if err != nil {
				return err
			}
			if err := a.Client.SetArchived(ctx, []string{conv.Hash}, !undo); err != nil {
				return err
			}
			action := "archived"
			if undo {
				action = "unarchived"
			}
			return a.Printer.Print(actionResult{Action: action, Item: conv.Hash, OK: true})
		},
	}
	cmd.Flags().BoolVar(&undo, "undo", false, "unarchive instead")
	return cmd
}
