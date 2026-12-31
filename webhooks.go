package main

import (
	"fmt"
	"net/url"
	"strings"
)

// Webhooks: the addresses that the phone tells about each text.

type webhook struct {
	ID, URL    string
	Events     []string
	Insecure   bool
	Enabled    bool
	CreatedVia string
	CreatedBy  *string
	Secret     string
}

// short is enough of the ID to tell it apart. findWebhook makes sure of that.
func (w webhook) short() string { return w.ID[:min(len(w.ID), 8)] }

func (a *app) webhooks([]string) error {
	var hooks []webhook
	answer, err := a.client.call("GET", "webhooks", nil, &hooks)
	if err != nil || a.raw(answer) {
		return err
	}
	if len(hooks) == 0 {
		fmt.Fprintln(a.out, "No webhooks yet: lds add-webhook <url>")
		return nil
	}
	return a.printWebhooks(hooks...)
}

func (a *app) printWebhooks(hooks ...webhook) error {
	table := a.table()
	fmt.Fprintln(table, "ID\tADDRESS\tEVENTS\tADDED BY\tSTATE")
	for _, hook := range hooks {
		state := map[bool]string{true: "on", false: "off"}[hook.Enabled]
		if hook.Insecure {
			state += ", accepts any certificate"
		}
		events := strings.ReplaceAll(strings.Join(hook.Events, ", "), "sms:", "")
		fmt.Fprintf(table, "%s\t%s\t%s\t%s\t%s\n", cell(hook.short()), cell(hook.URL), cell(events), cell(or(hook.CreatedBy, hook.CreatedVia)), state)
	}
	return table.Flush()
}

// findWebhook looks a webhook up by its address, its ID, or the start of its ID.
func (a *app) findWebhook(name string) (webhook, error) {
	var hooks, found []webhook
	if _, err := a.client.call("GET", "webhooks", nil, &hooks); err != nil {
		return webhook{}, err
	}
	for _, hook := range hooks {
		if hook.ID == name {
			return hook, nil
		}
		if hook.URL == name || (len(name) >= 4 && strings.HasPrefix(hook.ID, strings.ToLower(name))) {
			found = append(found, hook)
		}
	}
	switch len(found) {
	case 1:
		return found[0], nil
	case 0:
		return webhook{}, fmt.Errorf("%s has no webhook %q. See lds webhooks", a.client.name(), name)
	}
	return webhook{}, fmt.Errorf("%s has %d webhooks that fit %q. Use the whole ID, see lds webhooks --json", a.client.name(), len(found), name)
}

func (a *app) addWebhook(words []string) error {
	fields := map[string]any{"url": words[0]}
	if len(words) > 1 {
		events := []string{}
		for _, event := range words[1:] {
			events = append(events, "sms:"+strings.TrimPrefix(event, "sms:"))
		}
		fields["events"] = events
	}
	if a.insecure {
		fields["insecure"] = true
	}
	var headers []map[string]any
	for _, name := range a.headers {
		value, err := a.secret("Value of the header " + name + ": ")
		if err != nil {
			return err
		}
		headers = append(headers, map[string]any{"key": name, "value": value, "isSecret": true})
	}
	if headers != nil {
		fields["headers"] = headers
	}
	if a.askForSign {
		secret, err := a.secret("Secret that signs the messages: ")
		if err != nil {
			return err
		}
		if secret == "" {
			return fmt.Errorf("the secret is empty. Without --secret, the phone makes one")
		}
		fields["secret"] = secret
	}
	var hook webhook
	answer, err := a.client.call("POST", "webhooks", fields, &hook)
	if err != nil || a.raw(answer) {
		return err
	}
	fmt.Fprintf(a.err, "%s now reports to %s. The ID of the webhook is %s.\n", a.client.name(), hook.URL, hook.short())
	if a.askForSign {
		return nil // Whoever has typed it knows it.
	}
	fmt.Fprintln(a.err, "Its secret signs each message, so that your server can tell who sent it.")
	a.once(hook.Secret)
	return nil
}

func (a *app) setWebhook(words []string) error {
	fields, err := fieldsOf(words[1:], [][2]string{{"enabled", "enabled"}})
	if err != nil {
		return err
	}
	hook, err := a.findWebhook(words[0])
	if err != nil {
		return err
	}
	answer, err := a.client.call("PATCH", "webhooks/"+url.PathEscape(hook.ID), fields, &hook)
	if err != nil || a.raw(answer) {
		return err
	}
	return a.printWebhooks(hook)
}

func (a *app) removeWebhook(words []string) error {
	hook, err := a.findWebhook(words[0])
	if err != nil {
		return err
	}
	if err := a.confirm(fmt.Sprintf("Delete the webhook to %s on %s?", hook.URL, a.client.name())); err != nil {
		return err
	}
	if _, err := a.client.call("DELETE", "webhooks/"+url.PathEscape(hook.ID), nil, nil); err != nil {
		return err
	}
	fmt.Fprintf(a.err, "Deleted the webhook to %s on %s.\n", hook.URL, a.client.name())
	return nil
}
