package webui

// URL prefixes the handlers redirect to, one constant each.
const (
	pathAusgaben   = "/ausgaben/"
	pathFinanzen   = "/finanzen"
	pathSecurity   = "/finanzen/wertpapiere/"
	pathKonto      = "/konto"
	pathAdminLinks = "/verwaltung/links"
	pathTrip       = "/orte/reisen/"
	pathTimeline   = "/orte/verlauf"
	pathGame       = "/schiffe/"
	pathPage       = "/seiten/"
	pathBike       = "/velo/velos/"
)

// tmplPageEdit is the template of the page form (new and edit).
const tmplPageEdit = "seiten/edit"

// editTitle is the title of the form that edits name.
func editTitle(name string) string { return name + " bearbeiten" }
