package main

import (
	"fmt"
	"net/url"
	"slices"
	"strings"
)

// API keys, with which other apps send and read texts. The keys for the admin page are only made on the phone.

type apiKey struct {
	ID, Name, Prefix     string
	Scopes               []string
	Enabled, NeedsReview bool
	LastUsedAt           *int64
	Key                  string
	// How much it may send. No countries are all of them, and 0 is no limit.
	Countries                           []string
	MaxParts, RatePerMinute, RatePerDay int
}

// limits says how much a key may send, in the words of set-key.
func (k apiKey) limits() string {
	var all []string
	if len(k.Countries) > 0 {
		all = append(all, "countries="+strings.Join(k.Countries, ","))
	}
	for _, limit := range []struct {
		name  string
		value int
	}{{"max-parts", k.MaxParts}, {"per-minute", k.RatePerMinute}, {"per-day", k.RatePerDay}} {
		if limit.value > 0 {
			all = append(all, fmt.Sprintf("%s=%d", limit.name, limit.value))
		}
	}
	if len(all) == 0 || !slices.Contains(k.Scopes, "send") {
		return "-"
	}
	return strings.Join(all, " ")
}

func (k apiKey) state() string {
	switch {
	case !k.Enabled:
		return "off"
	case k.NeedsReview:
		return "on, but look at its permissions"
	}
	return "on"
}

func (a *app) keys([]string) error {
	var keys []apiKey
	answer, err := a.client.call("GET", "keys", nil, &keys)
	if err != nil || a.raw(answer) {
		return err
	}
	if len(keys) == 0 {
		fmt.Fprintln(a.out, "No API keys yet: lds add-key <name>")
		return nil
	}
	return a.print(keys...)
}

func (a *app) print(keys ...apiKey) error {
	table := a.table()
	fmt.Fprintln(table, "KEY\tSTARTS WITH\tPERMISSIONS\tLAST USED\tSTATE\tSENDING LIMITS")
	for _, key := range keys {
		used := "never"
		if key.LastUsedAt != nil {
			used = when(*key.LastUsedAt)
		}
		fmt.Fprintf(table, "%s\t%s\t%s\t%s\t%s\t%s\n", cell(key.Name), cell(key.Prefix), cell(strings.Join(key.Scopes, ", ")), used, key.state(), cell(key.limits()))
	}
	return table.Flush()
}

// find looks a key up by what people call it.
func (a *app) findKey(name string) (apiKey, error) {
	var keys, found []apiKey
	if _, err := a.client.call("GET", "keys", nil, &keys); err != nil {
		return apiKey{}, err
	}
	for _, key := range keys {
		if key.ID == name || key.Prefix == name {
			return key, nil
		}
		if strings.EqualFold(key.Name, name) {
			found = append(found, key)
		}
	}
	switch len(found) {
	case 1:
		return found[0], nil
	case 0:
		return apiKey{}, fmt.Errorf("%s has no API key %q. See lds keys", a.client.name(), name)
	}
	return apiKey{}, fmt.Errorf("%s has %d API keys called %q. Use how it starts instead, see lds keys", a.client.name(), len(found), name)
}

func (a *app) addKey(words []string) error {
	fields := map[string]any{"name": words[0]}
	if len(words) > 1 {
		fields["scopes"] = words[1:]
	}
	var key apiKey
	answer, err := a.client.call("POST", "keys", fields, &key)
	if err != nil || a.raw(answer) {
		return err
	}
	fmt.Fprintf(a.err, "%s may now use %s with: %s\n", key.Name, a.client.name(), strings.Join(key.Scopes, ", "))
	a.once(key.Key)
	return nil
}

// once shows a new secret, alone on the standard output. So a script can take it from there.
func (a *app) once(secret string) {
	fmt.Fprintln(a.err, "Copy this now. The phone never shows it again:")
	fmt.Fprintln(a.out, secret)
}

func (a *app) setKey(words []string) error {
	fields, err := fieldsOf(words[1:], [][2]string{
		{"enabled", "enabled"}, {"permissions", "scopes"},
		{"countries", "countries"}, {"max-parts", "maxParts"}, {"per-minute", "ratePerMinute"}, {"per-day", "ratePerDay"},
	})
	if err != nil {
		return err
	}
	if err := a.mayLimit(fields); err != nil {
		return err
	}
	key, err := a.findKey(words[0])
	if err != nil {
		return err
	}
	answer, err := a.client.call("PATCH", "keys/"+url.PathEscape(key.ID), fields, &key)
	if err != nil || a.raw(answer) {
		return err
	}
	return a.print(key)
}

// mayLimit says so if the app on the phone is too old for sending limits.
func (a *app) mayLimit(fields map[string]any) error {
	wanted := false
	for _, name := range []string{"countries", "maxParts", "ratePerMinute", "ratePerDay"} {
		_, there := fields[name]
		wanted = wanted || there
	}
	if !wanted {
		return nil
	}
	var status struct {
		Version  string
		Features []string
	}
	if _, err := a.client.call("GET", "status", nil, &status); err != nil {
		return err
	}
	if !slices.Contains(status.Features, "send-limits") {
		return fmt.Errorf("LazyDroidSMS %s on %s has no sending limits yet. Update it: lds update", status.Version, a.client.name())
	}
	return nil
}

func (a *app) renewKey(words []string) error {
	key, err := a.findKey(words[0])
	if err != nil {
		return err
	}
	if err := a.confirm(fmt.Sprintf("Give the key %s on %s a new value? Whoever uses the old one is locked out at once.", key.Name, a.client.name())); err != nil {
		return err
	}
	answer, err := a.client.call("POST", "keys/"+url.PathEscape(key.ID)+"/regenerate", nil, &key)
	if err != nil || a.raw(answer) {
		return err
	}
	a.once(key.Key)
	return nil
}

func (a *app) removeKey(words []string) error {
	key, err := a.findKey(words[0])
	if err != nil {
		return err
	}
	if err := a.confirm(fmt.Sprintf("Revoke the key %s on %s, and delete the webhooks it has added?", key.Name, a.client.name())); err != nil {
		return err
	}
	if _, err := a.client.call("DELETE", "keys/"+url.PathEscape(key.ID), nil, nil); err != nil {
		return err
	}
	fmt.Fprintf(a.err, "Revoked %s on %s.\n", key.Name, a.client.name())
	return nil
}
