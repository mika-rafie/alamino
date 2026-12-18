package db

import (
	"context"
	"reflect"
	"testing"
	"time"
)

func TestAQualitySampleIsStoredAndReadBackTheLastFirst(t *testing.T) {
	d, p := withProject(t)
	ctx := context.Background()
	worst, coverage := 31.5, 0.625
	killed, survived := int64(4), int64(1)
	first := QualitySample{
		ProjectID: p.ID, Commit: "c0ffee", MeasuredAt: time.Date(2026, 5, 6, 7, 8, 9, 0, time.UTC), Tools: "digest",
		Functions: 12, CRAPWorst: &worst, CRAPAbove: 2, Duplicates: 3, MutantsKilled: &killed, MutantsSurvived: &survived,
		Coverage: &coverage, TestsPassed: 2, TestsFailed: 1, Detail: []byte(`{"version":1}`),
	}
	// A sample that measured nothing it could score keeps NULL scores.
	second := QualitySample{ProjectID: p.ID, Commit: "c0ffee", MeasuredAt: first.MeasuredAt.Add(time.Hour), Tools: "digest", Detail: []byte(`{}`)}
	var err error
	if first.ID, err = d.AddQualitySample(ctx, first); err != nil {
		t.Fatal(err)
	}
	if second.ID, err = d.AddQualitySample(ctx, second); err != nil {
		t.Fatal(err)
	}
	got, err := d.QualitySamples(ctx, p.ID, 10)
	if err != nil {
		t.Fatal(err)
	}
	if want := []QualitySample{second, first}; !reflect.DeepEqual(got, want) {
		t.Errorf("the samples read back as\n%+v\nwant\n%+v", got, want)
	}
	if got, _ := d.QualitySamples(ctx, p.ID, 1); len(got) != 1 || got[0].ID != second.ID {
		t.Errorf("one sample asked for: %+v", got)
	}

	// A project's samples go with it.
	if _, err := d.sql.ExecContext(ctx, `DELETE FROM project WHERE id = ?`, p.ID); err != nil {
		t.Fatal(err)
	}
	if got, err := d.QualitySamples(ctx, p.ID, 10); err != nil || len(got) != 0 {
		t.Errorf("the samples of a removed project: %+v (err %v)", got, err)
	}
}
