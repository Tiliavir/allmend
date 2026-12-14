package places

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"math"
	"path"
	"strings"
	"time"

	"github.com/tiliavir/allmend/internal/account"
	"github.com/tiliavir/allmend/internal/id"
)

// Service implements the Orte use cases. Data scope "privat, lesbar" for
// Reisen: others with access read an owner's trips (account.Readable).
// Verlauf and Karte are the owner's only; only the owner writes.
type Service struct {
	Repo     Repository
	Accounts interface {
		Get(ctx context.Context, id string) (account.Account, error)
	}
	Now func() time.Time
	Loc *time.Location // Europe/Zurich: dates without a zone
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

func (s *Service) loc() *time.Location {
	if s.Loc != nil {
		return s.Loc
	}
	return time.UTC
}

// ── trips ─────────────────────────────────────────────

// readable returns ErrNotFound unless viewer may read owner's trips.
func (s *Service) readable(ctx context.Context, viewer account.Account, ownerID string) error {
	o, err := s.Accounts.Get(ctx, ownerID)
	if errors.Is(err, account.ErrNotFound) || (err == nil && !account.Readable(account.Orte, viewer, o)) {
		return ErrNotFound
	}
	return err
}

// Trips lists the trips of owner that viewer may read: newest range first,
// trips without a range last.
func (s *Service) Trips(ctx context.Context, viewer account.Account, ownerID string) ([]List, error) {
	if err := s.readable(ctx, viewer, ownerID); err != nil {
		return nil, err
	}
	return s.Repo.Lists(ctx, ownerID)
}

// Trip loads one trip of owner that viewer may read, with its places and track.
func (s *Service) Trip(ctx context.Context, viewer account.Account, ownerID, id string) (List, []Place, []TrackPoint, error) {
	if err := s.readable(ctx, viewer, ownerID); err != nil {
		return List{}, nil, nil, err
	}
	l, ps, err := s.Repo.List(ctx, ownerID, id)
	if err != nil {
		return l, nil, nil, err
	}
	track, err := s.Repo.Track(ctx, ownerID, l.ID)
	return l, ps, track, err
}

// TripForm holds what the import form may set; empty fields come from the file.
type TripForm struct {
	Name, Description, DateFrom, DateTo string
}

// ImportTrip stores a trip from a KML or KMZ file of a. Form fields win over
// the file; a trip without a range is refused, as is the same file twice.
func (s *Service) ImportTrip(ctx context.Context, a account.Account, fileName string, data []byte, f TripForm) (List, error) {
	fileName = path.Base(strings.ReplaceAll(fileName, `\`, "/"))
	var t KMLTrip
	var err error
	switch strings.ToLower(path.Ext(fileName)) {
	case ".kmz":
		t, err = ParseKMZ(data, s.loc())
	case ".kml":
		t, err = ParseKML(strings.NewReader(string(data)), s.loc())
	default:
		return List{}, &InvalidError{Problems{"Nur .kml- oder .kmz-Dateien"}}
	}
	if err != nil {
		return List{}, &InvalidError{Problems{"Datei: " + err.Error()}}
	}
	l := List{ID: id.New(), OwnerID: a.ID, Name: t.Name, Description: t.Description, DateFrom: t.DateFrom, DateTo: t.DateTo, SourceFile: fileName}
	if v := strings.TrimSpace(f.Name); v != "" {
		l.Name = v
	}
	if v := strings.TrimSpace(f.Description); v != "" {
		l.Description = v
	}
	if f.DateFrom != "" || f.DateTo != "" {
		l.DateFrom, l.DateTo = f.DateFrom, f.DateTo
	}
	if err := CheckTrip(l); err != nil {
		return l, err
	}
	sum := sha256.Sum256(data)
	l.SHA256 = hex.EncodeToString(sum[:])
	for i := range t.Places {
		t.Places[i].ID, t.Places[i].OwnerID = id.New(), a.ID
	}
	l.PlaceCount, l.TrackCount = len(t.Places), len(t.Track)
	return l, s.Repo.InsertTrip(ctx, l, t.Places, t.Track)
}

// SaveTrip changes name, description and range of one of a's trips. Once
// set, the range is required.
func (s *Service) SaveTrip(ctx context.Context, a account.Account, l List) (List, error) {
	if err := CheckTrip(l); err != nil {
		return l, err
	}
	if _, _, err := s.Repo.List(ctx, a.ID, l.ID); err != nil {
		return l, err
	}
	l.OwnerID = a.ID
	return l, s.Repo.UpdateTrip(ctx, l)
}

// ── location history ──────────────────────────────────

// ImportResult says what an import did.
type ImportResult struct {
	Import Import
	// Gap: the file starts after the newest stored time, so everything
	// between Mark and First is missing.
	Gap         bool
	Mark, First time.Time
}

// timelineImport writes the new part of a Timeline.json and counts it.
type timelineImport struct {
	imp  *Import
	has  bool      // there is stored history
	mark time.Time // its newest time
	seen map[pointKey]struct{}
}

// pointKey: points repeated within the file (overlapping segments) count once.
type pointKey struct {
	ms       int64
	lat, lon float64
}

func (ti *timelineImport) point(ctx context.Context, sink ImportSink, p Point) error {
	k := pointKey{p.At.UnixMilli(), p.Latitude, p.Longitude}
	if _, dup := ti.seen[k]; dup || (ti.has && !p.At.After(ti.mark)) {
		ti.imp.Skipped++
		return nil
	}
	ti.seen[k] = struct{}{}
	ti.imp.Points++
	return sink.Point(ctx, p)
}

func (ti *timelineImport) stay(ctx context.Context, sink ImportSink, st Stay) error {
	if ti.has && !st.Start.After(ti.mark) {
		ti.imp.Skipped++
		return nil
	}
	ti.imp.Stays++
	return sink.Stay(ctx, st)
}

// errNothingNew rolls back an import that added nothing.
var errNothingNew = errors.New("places: nothing new")

// ImportTimeline appends the new part of a Timeline.json to a's location
// history: only entries after the newest stored time; older ones are
// skipped and counted. The file is read as a stream and written while it is
// read, all in one transaction: a bad entry anywhere stores nothing.
// Nothing new → nothing is stored (Import.ID "").
func (s *Service) ImportTimeline(ctx context.Context, a account.Account, fileName string, r io.Reader) (ImportResult, error) {
	mark, has, err := s.Repo.Mark(ctx, a.ID)
	if err != nil {
		return ImportResult{}, err
	}
	res := ImportResult{Mark: mark}
	imp := Import{ID: id.New(), OwnerID: a.ID, Kind: "timeline", FileName: path.Base(strings.ReplaceAll(fileName, `\`, "/")), At: s.now()}
	if imp.FileName == "" || imp.FileName == "." || imp.FileName == "/" {
		imp.FileName = "Timeline.json"
	}
	var parseErr error
	ti := &timelineImport{imp: &imp, has: has, mark: mark, seen: map[pointKey]struct{}{}}
	err = s.Repo.InsertImport(ctx, imp, func(sink ImportSink) (Import, error) {
		first, err := ReadTimeline(r, func(p Point) error { return ti.point(ctx, sink, p) }, func(st Stay) error { return ti.stay(ctx, sink, st) })
		res.First = first
		if IsInputError(err) {
			parseErr = err
		}
		if err != nil {
			return imp, err
		}
		if imp.Points == 0 && imp.Stays == 0 {
			return imp, errNothingNew
		}
		return imp, nil
	})
	if parseErr != nil {
		return ImportResult{}, &InvalidError{Problems{"Import abgebrochen, nichts gespeichert: " + parseErr.Error()}}
	}
	res.Gap = has && !res.First.IsZero() && res.First.After(mark)
	if errors.Is(err, errNothingNew) {
		res.Import = Import{Skipped: imp.Skipped}
		return res, nil
	}
	if err != nil {
		return ImportResult{}, err
	}
	res.Import = imp
	return res, nil
}

// ── heatmap ───────────────────────────────────────────

// CellDeg is the heatmap cell size in degrees for a map zoom level: about
// 8 screen pixels.
func CellDeg(zoom int) float64 {
	return 360 / (256 * math.Pow(2, float64(zoom))) * 8
}

// Heat returns the heatmap cells of a's data for zoom and view.
func (s *Service) Heat(ctx context.Context, a account.Account, zoom int, b Box) ([]Cell, error) {
	if zoom < 0 || zoom > 19 || !validLatLon(b.South, b.West) || !validLatLon(b.North, b.East) || b.North < b.South || b.East < b.West {
		return nil, &InvalidError{Problems{"Kartenausschnitt ungültig"}}
	}
	return s.Repo.Heat(ctx, a.ID, CellDeg(zoom), b)
}

// ── own data: Verlauf and Karte are the owner's only ──

// DeleteTrip removes one of a's trips with its track and the places of no other trip.
func (s *Service) DeleteTrip(ctx context.Context, a account.Account, id string) error {
	return s.Repo.DeleteTrip(ctx, a.ID, id)
}

// Days lists the days of a's Verlauf with points or stays, ascending.
func (s *Service) Days(ctx context.Context, a account.Account) ([]string, error) {
	return s.Repo.Days(ctx, a.ID)
}

// Day loads the points and stays of one day of a's Verlauf.
func (s *Service) Day(ctx context.Context, a account.Account, day string) ([]Point, []Stay, error) {
	pts, err := s.Repo.PointsOn(ctx, a.ID, day)
	if err != nil {
		return nil, nil, err
	}
	stays, err := s.Repo.StaysOn(ctx, a.ID, day)
	return pts, stays, err
}

// PointsBetween loads a's Verlauf from fromDay to toDay (inclusive).
func (s *Service) PointsBetween(ctx context.Context, a account.Account, fromDay, toDay string) ([]Point, error) {
	return s.Repo.PointsBetween(ctx, a.ID, fromDay, toDay)
}

// Imports lists a's imports, newest first.
func (s *Service) Imports(ctx context.Context, a account.Account) ([]Import, error) {
	return s.Repo.Imports(ctx, a.ID)
}

// DeleteImport undoes one of a's imports with its points and stays.
func (s *Service) DeleteImport(ctx context.Context, a account.Account, id string) error {
	return s.Repo.DeleteImport(ctx, a.ID, id)
}

// Bounds is the box around everything a's Karte shows; ok false if empty.
func (s *Service) Bounds(ctx context.Context, a account.Account) (Box, bool, error) {
	return s.Repo.Bounds(ctx, a.ID)
}
