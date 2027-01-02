package goatcounter

import (
	"context"
	"time"

	"zgo.at/errors"
	"zgo.at/guru"
	"zgo.at/zdb"
	"zgo.at/zstd/ztime"
)

type AnnotationID int32

// Maximum number of annotations for one site.
const maxAnnotations = 5000

// Annotation is a note about something that happened on a day, such as a new
// release or a newsletter.
type Annotation struct {
	ID   AnnotationID `db:"annotation_id,id" json:"id"`
	Site SiteID       `db:"site_id" json:"-"`

	// Day as YYYY-MM-DD.
	Day       string    `db:"day" json:"day"`
	Text      string    `db:"text" json:"text"`
	CreatedAt time.Time `db:"created_at" json:"created_at"`
}

func (Annotation) Table() string { return "annotations" }

var (
	_ zdb.Defaulter = &Annotation{}
	_ zdb.Validator = &Annotation{}
)

func (a *Annotation) Defaults(ctx context.Context) {
	a.Site = MustGetSite(ctx).ID
	if a.CreatedAt.IsZero() {
		a.CreatedAt = ztime.Now(ctx)
	}
}

func (a *Annotation) Validate(ctx context.Context) error {
	v := NewValidate(ctx)
	v.Required("site_id", a.Site)
	v.Required("day", a.Day)
	v.Date("day", a.Day, "2006-01-02")
	v.Required("text", a.Text)
	v.UTF8("text", a.Text)
	v.Len("text", a.Text, 1, 500)
	return v.ErrorOrNil()
}

// Insert a new annotation.
func (a *Annotation) Insert(ctx context.Context) error {
	if a.ID > 0 {
		return errors.New("ID > 0")
	}
	var n int
	err := zdb.Get(ctx, &n, `/* Annotation.Insert */
		select count(*) from annotations where site_id=?`, MustGetSite(ctx).ID)
	if err != nil {
		return errors.Wrap(err, "Annotation.Insert")
	}
	if n >= maxAnnotations {
		return guru.Errorf(400, "can't add more than %d annotations", maxAnnotations)
	}
	return errors.Wrap(zdb.Insert(ctx, a), "Annotation.Insert")
}

// Delete an annotation by ID.
func (a *Annotation) Delete(ctx context.Context, id AnnotationID) error {
	n, err := zdb.NumRows(ctx, `/* Annotation.Delete */
		delete from annotations where annotation_id=? and site_id=?`, id, MustGetSite(ctx).ID)
	if err != nil {
		return errors.Wrapf(err, "Annotation.Delete(%d)", id)
	}
	if n == 0 {
		return guru.New(404, "annotation not found")
	}
	return nil
}

type Annotations []Annotation

// List all annotations in the given time period.
func (a *Annotations) List(ctx context.Context, rng ztime.Range) error {
	*a = Annotations{}
	err := zdb.Select(ctx, a, `/* Annotations.List */
		select annotation_id, site_id, substr(cast(day as text), 1, 10) as day, text, created_at
		from annotations
		where site_id = :site and day >= :start and day <= :end
		order by day, annotation_id`, map[string]any{
		"site":  MustGetSite(ctx).ID,
		"start": rng.Start.Format("2006-01-02"),
		"end":   rng.End.Format("2006-01-02"),
	})
	return errors.Wrap(err, "Annotations.List")
}
