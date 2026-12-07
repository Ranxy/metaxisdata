package pg

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
)

// Every COMMENT writer shares one emitter, so the exact statement text is the
// contract: the schema string is pasted by operators and executed by the
// migration generator. The index case pins a real defect: its terminator used to
// be a raw string with literal backslashes, which glued the next statement onto
// the comment instead of starting a new line.
func TestCommentWritersEmitExecutableStatements(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		call func() (string, error)
		want string
	}{
		{
			name: "trigger",
			call: func() (string, error) {
				var b strings.Builder
				err := writeTriggerComment(&b, "public", "t", &storepb.TriggerMetadata{Name: "tg", Comment: "it's"})
				return b.String(), err
			},
			want: `COMMENT ON TRIGGER "tg" ON "public"."t" IS 'it''s';` + "\n\n",
		},
		{
			name: "materialized view",
			call: func() (string, error) {
				var b strings.Builder
				err := writeMaterializedViewComment(&b, "public", &storepb.MaterializedViewMetadata{Name: "mv", Comment: "c"})
				return b.String(), err
			},
			want: `COMMENT ON MATERIALIZED VIEW "public"."mv" IS 'c';` + "\n\n",
		},
		{
			name: "view",
			call: func() (string, error) {
				var b strings.Builder
				err := writeViewComment(&b, "public", &storepb.ViewMetadata{Name: "v", Comment: "c"})
				return b.String(), err
			},
			want: `COMMENT ON VIEW "public"."v" IS 'c';` + "\n\n",
		},
		{
			name: "index",
			call: func() (string, error) {
				var b strings.Builder
				err := writeIndexComment(&b, "public", &storepb.IndexMetadata{Name: "idx", Comment: "c"})
				return b.String(), err
			},
			want: `COMMENT ON INDEX "public"."idx" IS 'c';` + "\n\n",
		},
		{
			name: "constraint",
			call: func() (string, error) {
				var b strings.Builder
				err := writeConstraintComment(&b, "public", "t", &storepb.IndexMetadata{Name: "fk", Comment: "c"})
				return b.String(), err
			},
			want: `COMMENT ON CONSTRAINT "fk" ON "public"."t" IS 'c';` + "\n\n",
		},
		{
			name: "column",
			call: func() (string, error) {
				var b strings.Builder
				err := writeColumnComment(&b, "public", "t", &storepb.ColumnMetadata{Name: "c", Comment: "x"})
				return b.String(), err
			},
			want: `COMMENT ON COLUMN "public"."t"."c" IS 'x';` + "\n\n",
		},
		{
			name: "table",
			call: func() (string, error) {
				var b strings.Builder
				err := writeTableComment(&b, "public", &storepb.TableMetadata{Name: "t", Comment: "c"})
				return b.String(), err
			},
			want: `COMMENT ON TABLE "public"."t" IS 'c';` + "\n\n",
		},
		{
			name: "function",
			call: func() (string, error) {
				var b strings.Builder
				err := writeFunctionComment(&b, "public", &storepb.FunctionMetadata{Signature: "fn()", Comment: "c"})
				return b.String(), err
			},
			want: `COMMENT ON FUNCTION "public".fn() IS 'c';` + "\n\n",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := tc.call()
			require.NoError(t, err)
			require.Equal(t, tc.want, got)
			require.NotContains(t, got, `\n`, "a raw-string terminator would leave a literal backslash-n in the DDL")
		})
	}
}
