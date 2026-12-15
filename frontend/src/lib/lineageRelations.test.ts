import { create, type MessageInitShape } from "@bufbuild/protobuf";
import { TimestampSchema } from "@bufbuild/protobuf/wkt";
import { describe, expect, it } from "vitest";
import { MetaType } from "@/types/proto-es/v1/database_service_pb";
import {
  type LineageRelation,
  LineageRelationSchema,
  RelationType,
} from "@/types/proto-es/v1/lineage_service_pb";
import { visibleDatasetRelations } from "./lineageRelations";

const RUN_1 = "openlineage:run:MODEL:ns:orders.build:run-1";
const RUN_2 = "openlineage:run:MODEL:ns:orders.build:run-2";
const OTHER_RUN = "openlineage:run:MODEL:ns:customers.build:run-3";
const SAME_NAME_OTHER_NAMESPACE =
  "openlineage:run:MODEL:other-ns:orders.build:run-4";
const JOB = "openlineage:task:MODEL:ns:orders.build";

function relation(
  overrides: MessageInitShape<typeof LineageRelationSchema>
): LineageRelation {
  return create(LineageRelationSchema, {
    id: 1n,
    metaGuid: RUN_1,
    metaType: MetaType.OPENLINEAGE,
    sourceGuid: "src",
    sourceColumn: "id",
    sourceType: MetaType.TABLE,
    targetGuid: "tgt",
    targetColumn: "id",
    targetType: MetaType.TABLE,
    relationType: RelationType.DIRECT,
    ...overrides,
  });
}

const sourceType = (item: LineageRelation) => item.sourceType;

describe("visibleDatasetRelations", () => {
  it("keeps the latest of two runs of one job", () => {
    const first = relation({
      id: 1n,
      metaGuid: RUN_1,
      updatedAt: create(TimestampSchema, { seconds: 1n }),
    });
    const second = relation({
      id: 2n,
      metaGuid: RUN_2,
      updatedAt: create(TimestampSchema, { seconds: 2n }),
    });

    const rows = visibleDatasetRelations([first, second], sourceType);

    expect(rows).toHaveLength(1);
    expect(rows[0].id).toBe(2n);
  });

  it("keeps a timestamped row over a copy without one", () => {
    const stamped = relation({
      id: 1n,
      updatedAt: create(TimestampSchema, { seconds: 1n }),
    });
    const unstamped = relation({ id: 2n });

    expect(
      visibleDatasetRelations([stamped, unstamped], sourceType)[0].id
    ).toBe(1n);
    expect(
      visibleDatasetRelations([unstamped, stamped], sourceType)[0].id
    ).toBe(1n);
  });

  it("compares sub-second timestamps", () => {
    const earlier = relation({
      id: 1n,
      updatedAt: create(TimestampSchema, { seconds: 1n, nanos: 5 }),
    });
    const later = relation({
      id: 2n,
      updatedAt: create(TimestampSchema, { seconds: 1n, nanos: 6 }),
    });

    expect(visibleDatasetRelations([earlier, later], sourceType)[0].id).toBe(
      2n
    );
    expect(visibleDatasetRelations([later, earlier], sourceType)[0].id).toBe(
      2n
    );
  });

  it("keeps a different job writing the same relation", () => {
    const rows = visibleDatasetRelations(
      [relation({ metaGuid: RUN_1 }), relation({ metaGuid: OTHER_RUN })],
      sourceType
    );

    expect(rows).toHaveLength(2);
  });

  it("keeps a same-named job in another namespace", () => {
    const rows = visibleDatasetRelations(
      [
        relation({ metaGuid: RUN_1 }),
        relation({ metaGuid: SAME_NAME_OTHER_NAMESPACE }),
      ],
      sourceType
    );

    expect(rows).toHaveLength(2);
  });

  it("keeps the SQL analyzer row beside the OpenLineage row", () => {
    const rows = visibleDatasetRelations(
      [
        relation({ metaGuid: RUN_1 }),
        relation({
          metaGuid: "test-pg;db;public;tgt",
          metaType: MetaType.TABLE,
          sourceType: MetaType.TABLE,
        }),
      ],
      sourceType
    );

    expect(rows).toHaveLength(2);
  });

  it("drops a relation whose related endpoint is a job", () => {
    const rows = visibleDatasetRelations(
      [
        relation({}),
        relation({
          metaGuid: JOB,
          sourceGuid: JOB,
          sourceType: MetaType.OPENLINEAGE,
        }),
      ],
      sourceType
    );

    expect(rows).toHaveLength(1);
    expect(rows[0].sourceGuid).toBe("src");
  });

  it("keeps relations whose transformation differs", () => {
    const rows = visibleDatasetRelations(
      [
        relation({
          transformations: [
            { operation: "DIRECT", expression: "a + b", functionName: "" },
          ],
        }),
        relation({
          transformations: [
            { operation: "DIRECT", expression: "a - b", functionName: "" },
          ],
        }),
      ],
      sourceType
    );

    expect(rows).toHaveLength(2);
  });
});
