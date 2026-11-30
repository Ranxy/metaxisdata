import { create } from "@bufbuild/protobuf";
import { timestampFromDate } from "@bufbuild/protobuf/wkt";
import { describe, expect, it } from "vitest";
import {
  QualityAgentMessageOrigin,
  QualityAgentMessageRole,
  QualityAgentSessionMessageSchema,
  QualityToolCallSchema,
} from "@/types/proto-es/v1/data_quality_service_pb";
import {
  buildAgentTranscriptRows,
  transcriptUnread,
} from "./qualityAgentTranscript";

const START = new Date("2026-11-07T10:00:00Z");
let seq = 0;

function message(
  overrides: Parameters<
    typeof create<typeof QualityAgentSessionMessageSchema>
  >[1]
) {
  seq += 1;
  return create(QualityAgentSessionMessageSchema, {
    name: `workspaces/ws/qualityAgentSessions/1/messages/${seq}`,
    seq: BigInt(seq),
    wake: 1,
    role: QualityAgentMessageRole.ASSISTANT,
    origin: QualityAgentMessageOrigin.MODEL,
    content: `message ${seq}`,
    createTime: timestampFromDate(START),
    ...overrides,
  });
}

describe("buildAgentTranscriptRows", () => {
  it("gives every wake a header and folds its runner notes into one row", () => {
    seq = 0;
    const wake = message({
      role: QualityAgentMessageRole.USER,
      origin: QualityAgentMessageOrigin.WAKE,
      wake: 2,
      content: "scheduled wake",
    });
    const turn = message({
      role: QualityAgentMessageRole.ENGINE,
      origin: QualityAgentMessageOrigin.RUNNER,
      wake: 2,
      content: "model turn 1 started",
    });
    const answer = message({ wake: 2, content: "the table is healthy" });
    const finished = message({
      role: QualityAgentMessageRole.ENGINE,
      origin: QualityAgentMessageOrigin.RUNNER,
      wake: 2,
      content: "wake finished: no finding",
    });

    const rows = buildAgentTranscriptRows([wake, turn, answer, finished]);

    expect(rows.map((row) => row.kind)).toEqual([
      "wake",
      "message",
      "message",
      "notes",
    ]);
    expect(rows[0].id).toBe("wake:2");
    expect(rows[1].id).toBe(`message:${wake.seq}`);
    expect(rows[2].id).toBe(`message:${answer.seq}`);
    const notes = rows[3];
    expect(notes.kind).toBe("notes");
    if (notes.kind === "notes") {
      expect(notes.notes.map((note) => note.content)).toEqual([
        "model turn 1 started",
        "wake finished: no finding",
      ]);
    }
  });

  it("keeps a tool result paired with its call out of the row list", () => {
    seq = 0;
    const call = create(QualityToolCallSchema, {
      id: "call-1",
      name: "get_target_summary",
      arguments: "{}",
    });
    const assistant = message({ toolCalls: [call] });
    const paired = message({
      role: QualityAgentMessageRole.TOOL,
      toolCallId: "call-1",
      toolName: "get_target_summary",
    });

    const rows = buildAgentTranscriptRows([assistant, paired]);

    expect(rows.map((row) => row.kind)).toEqual(["wake", "message"]);
    expect(rows[1].kind === "message" && rows[1].message.seq).toBe(
      assistant.seq
    );
  });

  it("keeps a tool result whose call is missing", () => {
    seq = 0;
    const orphan = message({
      role: QualityAgentMessageRole.TOOL,
      toolCallId: "call-lost",
      toolName: "get_target_summary",
    });

    const rows = buildAgentTranscriptRows([orphan]);

    expect(rows.map((row) => row.kind)).toEqual(["wake", "message"]);
    expect(rows[1].kind === "message" && rows[1].message.seq).toBe(orphan.seq);
  });

  it("returns no rows for an empty transcript", () => {
    expect(buildAgentTranscriptRows([])).toEqual([]);
  });
});

describe("transcriptUnread", () => {
  it("counts messages newer than the watermark and anchors on the first one", () => {
    seq = 0;
    const first = message({});
    const second = message({});
    const engine = message({
      role: QualityAgentMessageRole.ENGINE,
      origin: QualityAgentMessageOrigin.RUNNER,
    });
    const third = message({});
    const rows = buildAgentTranscriptRows([first, second, engine, third]);

    expect(transcriptUnread(rows, first.seq)).toEqual({
      anchorSeq: second.seq,
      count: 2,
    });
    expect(transcriptUnread(rows, third.seq)).toEqual({
      anchorSeq: undefined,
      count: 0,
    });
    expect(transcriptUnread(rows, 0n)).toEqual({
      anchorSeq: first.seq,
      count: 3,
    });
  });
});
