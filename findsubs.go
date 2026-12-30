package main

// Subtitles that a title doesn't have yet. The media server looks for them online, with the service its owner set up, and adds the one that is chosen.

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"net/url"
	"regexp"
)

// subLanguages are the ones to choose from, with Plex's shorter names for them.
var subLanguages = map[string]string{"eng": "en", "jpn": "ja", "spa": "es", "fre": "fr", "ger": "de", "ita": "it", "por": "pt", "kor": "ko", "chi": "zh"}

var plexFound = regexp.MustCompile(`^/library/streams/\d+$`)

// FoundSub is one that a server found. ID is what the server wants to hear to add it.
type FoundSub struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	From  string `json:"from,omitempty"`
	Exact bool   `json:"exact,omitempty"` // made for this very file
	SDH   bool   `json:"sdh,omitempty"`   // for the deaf and hard of hearing
}

func (p *Plex) MayFindSubs(context.Context) (bool, error) { return true, nil }

func (p *Plex) FindSubs(ctx context.Context, id, lang string) ([]FoundSub, error) {
	var out struct {
		MediaContainer struct {
			Stream []struct {
				Key, Codec, Title, DisplayTitle, ProviderTitle string
				HearingImpaired, PerfectMatch                  any // true, 1 or "1", depending on the version
			}
		}
	}
	q := url.Values{"language": {subLanguages[lang]}, "hearingImpaired": {"0"}, "forced": {"0"}}
	if err := fetch(ctx, p.client(), "GET", p.URL+"/library/metadata/"+id+"/subtitles?"+q.Encode(), p.Headers("mizly"), nil, &out); err != nil {
		return nil, err
	}
	yes := func(v any) bool { return v == true || v == 1.0 || v == "1" }
	var found []FoundSub
	for _, s := range out.MediaContainer.Stream {
		if plexFound.MatchString(s.Key) {
			add := url.Values{"key": {s.Key}, "codec": {s.Codec}, "language": {lang}, "providerTitle": {s.ProviderTitle}}
			found = append(found, FoundSub{add.Encode(), cmp.Or(s.Title, s.DisplayTitle, "Subtitles"), s.ProviderTitle, yes(s.PerfectMatch), yes(s.HearingImpaired)})
		}
	}
	return found, nil
}

func (p *Plex) AddSub(ctx context.Context, id, found string) error {
	said, err := url.ParseQuery(found)
	if err != nil || !plexFound.MatchString(said.Get("key")) {
		return errBadID
	}
	q := url.Values{}
	for _, k := range []string{"key", "codec", "language", "providerTitle"} {
		q.Set(k, said.Get(k))
	}
	return fetch(ctx, p.client(), "PUT", p.URL+"/library/metadata/"+id+"/subtitles?"+q.Encode(), p.Headers("mizly"), nil, nil)
}

// MayFindSubs asks for the permission that an owner gives: Jellyfin and Emby have their own name for it. Whoever runs the server always has it.
func (e *EmbyFamily) MayFindSubs(ctx context.Context) (bool, error) {
	var me struct {
		Policy struct{ IsAdministrator, EnableSubtitleManagement, EnableSubtitleDownloading bool }
	}
	err := e.get(ctx, "/Users/"+e.UserID, url.Values{}, &me)
	return me.Policy.IsAdministrator && e.Type != "silo" || me.Policy.EnableSubtitleManagement || me.Policy.EnableSubtitleDownloading, err
}

// remoteSubs is where a server looks for them. Emby wants to know which file it is for.
func (e *EmbyFamily) remoteSubs(ctx context.Context, id, last string) (string, error) {
	at := e.URL + "/Items/" + id + "/RemoteSearch/Subtitles/" + url.PathEscape(last)
	if e.Type != "emby" {
		return at, nil
	}
	var page struct{ Items []embyItem }
	if err := e.get(ctx, "/Items", url.Values{"Ids": {id}, "Fields": {"MediaSources"}}, &page); err != nil {
		return "", err
	}
	if len(page.Items) == 0 || len(page.Items[0].MediaSources) == 0 {
		return "", statusError(404)
	}
	return at + "?" + url.Values{"MediaSourceId": {page.Items[0].MediaSources[0].ID}}.Encode(), nil
}

func (e *EmbyFamily) FindSubs(ctx context.Context, id, lang string) ([]FoundSub, error) {
	at, err := e.remoteSubs(ctx, id, lang)
	if err != nil {
		return nil, err
	}
	var all []struct {
		ID, Name, ProviderName                          string
		IsHashMatch, HearingImpaired, IsHearingImpaired bool
	}
	if err := fetch(ctx, e.client(), "GET", at, e.Headers("mizly"), nil, &all); err != nil {
		return nil, err
	}
	var found []FoundSub
	for _, s := range all {
		if s.ID != "" {
			found = append(found, FoundSub{s.ID, cmp.Or(s.Name, "Subtitles"), s.ProviderName, s.IsHashMatch, s.HearingImpaired || s.IsHearingImpaired})
		}
	}
	return found, nil
}

func (e *EmbyFamily) AddSub(ctx context.Context, id, found string) error {
	at, err := e.remoteSubs(ctx, id, found)
	if err != nil {
		return err
	}
	return fetch(ctx, e.client(), "POST", at, e.Headers("mizly"), nil, nil)
}

// subsRefused says why it didn't work, as far as Mizly can tell.
func subsRefused(on Adapter, err error) error {
	var status statusError
	if !errors.As(err, &status) {
		return err
	}
	if status == 401 || status == 403 {
		return userError(on.Conn().Name + " doesn't let you add subtitles. Its owner can allow it")
	}
	return userError(on.Conn().Name + " couldn't get subtitles right now. Its subtitle service may be busy, or have a daily limit")
}

// findSubs says what a server finds. Without a title it says whether this person may look at all.
func (a *App) findSubs(_ http.ResponseWriter, r *http.Request, u *User) (any, error) {
	q := r.URL.Query()
	id, lang := q.Get("id"), q.Get("lang")
	on, err := u.all.find(q.Get("server"), id)
	if err != nil {
		return nil, err
	}
	own := on.Conn().Own // on a shared one they would be added in its owner's name
	if id == "" {
		may := false
		if own {
			may, err = on.MayFindSubs(r.Context())
		}
		return object{"may": may}, err
	}
	if !own || subLanguages[lang] == "" {
		return nil, errBadID
	}
	found, err := on.FindSubs(r.Context(), id, lang)
	if err != nil {
		return nil, subsRefused(on, err)
	}
	return object{"found": append([]FoundSub{}, found[:min(len(found), 40)]...)}, nil
}

func (a *App) addSub(w http.ResponseWriter, r *http.Request, u *User) (any, error) {
	var d struct{ Server, ID, Found string }
	if err := read(w, r, &d); err != nil {
		return nil, err
	}
	on, err := u.all.find(d.Server, d.ID)
	if err != nil || d.ID == "" || d.Found == "" || len(d.Found) > 1000 || !on.Conn().Own {
		return nil, errBadID
	}
	if err := on.AddSub(r.Context(), d.ID, d.Found); err != nil {
		return nil, subsRefused(on, err)
	}
	return object{}, nil
}
