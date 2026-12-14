package places

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"path"
	"strconv"
	"strings"
	"time"
)

// KMLTrip is what ParseKML takes from a KML or KMZ file.
type KMLTrip struct {
	Name, Description string
	DateFrom, DateTo  string // from the document's TimeSpan or the track times; may be ""
	Places            []Place
	Track             []TrackPoint
}

// ParseKMZ opens a KMZ archive and parses its main document: doc.kml, or the
// only .kml file in it.
func ParseKMZ(data []byte, loc *time.Location) (KMLTrip, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return KMLTrip{}, errors.New("Datei ist kein gültiges KMZ (ZIP)")
	}
	var main *zip.File
	var kmls []*zip.File
	for _, f := range zr.File {
		if strings.EqualFold(path.Ext(f.Name), ".kml") {
			kmls = append(kmls, f)
			if strings.EqualFold(f.Name, "doc.kml") {
				main = f
			}
		}
	}
	if main == nil {
		if len(kmls) != 1 {
			return KMLTrip{}, fmt.Errorf("KMZ enthält %d KML-Dateien und keine doc.kml", len(kmls))
		}
		main = kmls[0]
	}
	rc, err := main.Open()
	if err != nil {
		return KMLTrip{}, fmt.Errorf("KMZ: %s lässt sich nicht öffnen", main.Name)
	}
	defer func() { _ = rc.Close() }()
	return ParseKML(io.LimitReader(rc, 256<<20), loc)
}

type kmlCoords struct {
	Coordinates string `xml:"coordinates"`
}

type kmlTrack struct {
	Whens  []string `xml:"when"`
	Coords []string `xml:"http://www.google.com/kml/ext/2.2 coord"`
}

type kmlGeometry struct {
	Points      []kmlCoords   `xml:"Point"`
	Lines       []kmlCoords   `xml:"LineString"`
	Tracks      []kmlTrack    `xml:"http://www.google.com/kml/ext/2.2 Track"`
	MultiTracks []kmlGeometry `xml:"http://www.google.com/kml/ext/2.2 MultiTrack"`
	Multi       []kmlGeometry `xml:"MultiGeometry"`
	Polygons    []struct{}    `xml:"Polygon"`
	Rings       []struct{}    `xml:"LinearRing"`
	Models      []struct{}    `xml:"Model"`
}

type kmlPlacemark struct {
	Name        string `xml:"name"`
	Description string `xml:"description"`
	kmlGeometry
}

// ParseKML reads a KML document: its name, description and TimeSpan, every
// Placemark with a Point as a place (name required) and every LineString and
// gx:Track, in document order, as one track. Polygons and models are
// refused, as is a file with neither places nor track. Dates without a zone
// are read in loc.
func ParseKML(r io.Reader, loc *time.Location) (KMLTrip, error) {
	k := &kmlReader{dec: xml.NewDecoder(r)}
	if err := k.read(); err != nil {
		return k.t, err
	}
	if len(k.t.Places) == 0 && len(k.t.Track) == 0 {
		return k.t, errors.New("Datei enthält weder Orte (Point) noch einen Track")
	}
	if k.begin != "" || k.end != "" {
		return k.t, k.timeSpan(loc)
	}
	k.t.DateFrom, k.t.DateTo = trackDates(k.t.Track, loc)
	return k.t, nil
}

// read walks the document; see start.
func (k *kmlReader) read() error {
	for {
		tok, err := k.dec.Token()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("Datei ist kein gültiges KML: %w", err)
		}
		switch e := tok.(type) {
		case xml.StartElement:
			if err := k.start(e); err != nil {
				return err
			}
		case xml.EndElement:
			k.stack = k.stack[:max(len(k.stack)-1, 0)]
		}
	}
}

// kmlReader is the state of ParseKML: the trip so far, the open elements
// above the current one and the document's TimeSpan.
type kmlReader struct {
	dec        *xml.Decoder
	t          KMLTrip
	stack      []string
	begin, end string
	n          int // placemarks so far
}

// start handles a start element: a Placemark, the document's name,
// description and TimeSpan are read whole; anything else is entered.
func (k *kmlReader) start(e xml.StartElement) error {
	parent, grand := "", ""
	if len(k.stack) > 0 {
		parent = k.stack[len(k.stack)-1]
	}
	if len(k.stack) > 1 {
		grand = k.stack[len(k.stack)-2]
	}
	name := e.Name.Local
	switch {
	case name == "Placemark":
		k.n++
		var pm kmlPlacemark
		if err := k.dec.DecodeElement(&pm, &e); err != nil {
			return fmt.Errorf("Placemark %d: %w", k.n, err)
		}
		if err := k.t.addPlacemark(k.n, pm); err != nil {
			return fmt.Errorf("Placemark %d: %w", k.n, err)
		}
		return nil
	case parent == "Document" && (name == "name" || name == "description"):
		return k.text(e, map[string]*string{"name": &k.t.Name, "description": &k.t.Description}[name])
	case parent == "TimeSpan" && grand == "Document" && (name == "begin" || name == "end"):
		return k.text(e, map[string]*string{"begin": &k.begin, "end": &k.end}[name])
	}
	k.stack = append(k.stack, name)
	return nil
}

// text reads the trimmed text of e into dst.
func (k *kmlReader) text(e xml.StartElement, dst *string) error {
	var s string
	if err := k.dec.DecodeElement(&s, &e); err != nil {
		return fmt.Errorf("Datei ist kein gültiges KML: %w", err)
	}
	*dst = strings.TrimSpace(s)
	return nil
}

// timeSpan sets the trip's dates from the document's TimeSpan.
func (k *kmlReader) timeSpan(loc *time.Location) error {
	from, err := kmlDate(k.begin, loc)
	if err != nil {
		return fmt.Errorf("TimeSpan begin: %w", err)
	}
	to, err := kmlDate(k.end, loc)
	if err != nil {
		return fmt.Errorf("TimeSpan end: %w", err)
	}
	k.t.DateFrom, k.t.DateTo = from, to
	return nil
}

// trackDates are the local days of the first and last timed track point
// ("" without times).
func trackDates(track []TrackPoint, loc *time.Location) (from, to string) {
	var first, last time.Time
	for _, p := range track {
		if p.At.IsZero() {
			continue
		}
		if first.IsZero() || p.At.Before(first) {
			first = p.At
		}
		if p.At.After(last) {
			last = p.At
		}
	}
	if first.IsZero() {
		return "", ""
	}
	return first.In(loc).Format(time.DateOnly), last.In(loc).Format(time.DateOnly)
}

func (t *KMLTrip) addPlacemark(n int, pm kmlPlacemark) error {
	return t.addGeometry(n, pm, pm.kmlGeometry)
}

func (t *KMLTrip) addGeometry(n int, pm kmlPlacemark, g kmlGeometry) error {
	if len(g.Polygons) > 0 || len(g.Rings) > 0 || len(g.Models) > 0 {
		return errors.New("Flächen und 3D-Modelle werden nicht unterstützt")
	}
	for _, p := range g.Points {
		if err := t.addPoint(pm, p.Coordinates); err != nil {
			return err
		}
	}
	for _, l := range g.Lines {
		if err := t.addLine(l.Coordinates); err != nil {
			return err
		}
	}
	for _, tr := range g.Tracks {
		pts, err := gxTrack(tr.Whens, tr.Coords)
		if err != nil {
			return err
		}
		t.Track = append(t.Track, pts...)
	}
	for _, sub := range append(g.MultiTracks, g.Multi...) {
		if err := t.addGeometry(n, pm, sub); err != nil {
			return err
		}
	}
	return nil
}

// addLine adds a LineString (two coordinates at least) to the track.
func (t *KMLTrip) addLine(coords string) error {
	pts, err := kmlCoordList(coords)
	if err != nil {
		return err
	}
	if len(pts) < 2 {
		return errors.New("LineString braucht mindestens zwei Koordinaten")
	}
	t.Track = append(t.Track, pts...)
	return nil
}

// addPoint adds the placemark's Point as a place; it needs a name.
func (t *KMLTrip) addPoint(pm kmlPlacemark, coords string) error {
	name := strings.TrimSpace(pm.Name)
	if name == "" {
		return errors.New("Ort ohne Namen")
	}
	pts, err := kmlCoordList(coords)
	if err != nil {
		return err
	}
	if len(pts) != 1 {
		return errors.New("Point braucht genau eine Koordinate")
	}
	t.Places = append(t.Places, Place{Name: name, Description: strings.TrimSpace(pm.Description), Latitude: pts[0].Latitude, Longitude: pts[0].Longitude})
	return nil
}

// gxTrack reads a gx:Track: one time per coordinate.
func gxTrack(whens, coords []string) ([]TrackPoint, error) {
	if len(whens) != len(coords) || len(coords) == 0 {
		return nil, fmt.Errorf("gx:Track hat %d Zeiten und %d Koordinaten", len(whens), len(coords))
	}
	out := make([]TrackPoint, 0, len(coords))
	for i, c := range coords {
		at, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(whens[i]))
		if err != nil {
			return nil, fmt.Errorf("gx:Track: Zeit %q ungültig", whens[i])
		}
		f := strings.Fields(c)
		if len(f) < 2 || len(f) > 3 {
			return nil, fmt.Errorf("gx:coord %q ungültig", c)
		}
		lat, lon, err := lonLat(f[0], f[1])
		if err != nil {
			return nil, err
		}
		out = append(out, TrackPoint{At: at.UTC(), Latitude: lat, Longitude: lon})
	}
	return out, nil
}

// kmlCoordList reads "lon,lat[,alt] lon,lat[,alt] …".
func kmlCoordList(s string) ([]TrackPoint, error) {
	var out []TrackPoint
	for _, tuple := range strings.Fields(s) {
		f := strings.Split(tuple, ",")
		if len(f) < 2 || len(f) > 3 {
			return nil, fmt.Errorf("Koordinate %q ungültig", tuple)
		}
		lat, lon, err := lonLat(f[0], f[1])
		if err != nil {
			return nil, err
		}
		out = append(out, TrackPoint{Latitude: lat, Longitude: lon})
	}
	if len(out) == 0 {
		return nil, errors.New("Koordinaten fehlen")
	}
	return out, nil
}

func lonLat(lonS, latS string) (float64, float64, error) {
	lon, err1 := strconv.ParseFloat(lonS, 64)
	lat, err2 := strconv.ParseFloat(latS, 64)
	if err1 != nil || err2 != nil || !validLatLon(lat, lon) {
		return 0, 0, fmt.Errorf("Koordinate %s,%s ungültig", lonS, latS)
	}
	return lat, lon, nil
}

// kmlDate reads a TimeSpan value (date or dateTime) as a local date.
func kmlDate(s string, loc *time.Location) (string, error) {
	if ValidDate(s) {
		return s, nil
	}
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return "", fmt.Errorf("%q ist kein Datum", s)
	}
	if strings.HasSuffix(s, "Z") {
		t = t.In(loc)
	}
	return t.Format(time.DateOnly), nil
}
