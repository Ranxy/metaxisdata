import {
  QualityAgentMessageRole,
  type QualityAgentSessionMessage,
} from "@/types/proto-es/v1/data_quality_service_pb";
import {
  type AgentWakeGroup,
  groupMessagesByWake,
  orphanToolResults,
} from "./qualityAgentSession";

/**
 * The work-session transcript as a flat list of rows.
 *
 * The reader's pane renders rows one per mounted element so a long history can
 * be windowed (an unmounted row keeps only its measured height) and so the
 * "new messages" line has a single place to sit. A row is the transcript's own
 * unit, not a message: one row carries a wake header, one carries a message, and
 * one carries the runner notes a wake recorded.
 *
 * The runner writes a "model turn N started" note for every model call, which
 * makes engine rows about a third of a long transcript; they are folded into one
 * disclosure per wake instead of competing with what the agent said. A tool
 * result stays paired with the call row that produced it, so only an orphan
 * result (an interrupted wake) gets a row of its own.
 */

export interface AgentTranscriptWakeRow {
  kind: "wake";
  /** Stable row id, used by the windowed renderer and the scroll anchor. */
  id: string;
  group: AgentWakeGroup;
}

export interface AgentTranscriptMessageRow {
  kind: "message";
  id: string;
  group: AgentWakeGroup;
  message: QualityAgentSessionMessage;
}

export interface AgentTranscriptNotesRow {
  kind: "notes";
  id: string;
  group: AgentWakeGroup;
  notes: QualityAgentSessionMessage[];
}

export type AgentTranscriptRow =
  | AgentTranscriptWakeRow
  | AgentTranscriptMessageRow
  | AgentTranscriptNotesRow;

/** Build the flat row list from a transcript, oldest first. */
export function buildAgentTranscriptRows(
  messages: readonly QualityAgentSessionMessage[]
): AgentTranscriptRow[] {
  const rows: AgentTranscriptRow[] = [];
  for (const group of groupMessagesByWake(messages)) {
    rows.push({ kind: "wake", id: `wake:${group.wake}`, group });
    const orphanResults = new Set(
      orphanToolResults(group.messages).map((message) => message.seq.toString())
    );
    const notes: QualityAgentSessionMessage[] = [];
    for (const message of group.messages) {
      if (message.role === QualityAgentMessageRole.ENGINE) {
        notes.push(message);
        continue;
      }
      // The call row renders its result, so a paired result must not appear twice.
      if (
        message.role === QualityAgentMessageRole.TOOL &&
        !orphanResults.has(message.seq.toString())
      ) {
        continue;
      }
      rows.push({
        kind: "message",
        id: `message:${message.seq}`,
        group,
        message,
      });
    }
    if (notes.length > 0) {
      rows.push({ kind: "notes", id: `notes:${group.wake}`, group, notes });
    }
  }
  return rows;
}

/** What a session's load left unread: where to resume and how much is new. */
export interface TranscriptUnread {
  /** The seq of the first loaded message newer than the watermark, if any. */
  anchorSeq?: bigint;
  /** How many loaded messages are newer than the watermark. */
  count: number;
}

/**
 * The loaded messages newer than a seq watermark.
 *
 * The count is in messages, not rows: a wake's folded runner notes are
 * bookkeeping, so counting them would overstate what the reader has to read.
 * Rows arrive in seq order, so the first match is the anchor.
 */
export function transcriptUnread(
  rows: readonly AgentTranscriptRow[],
  seq: bigint
): TranscriptUnread {
  let anchorSeq: bigint | undefined;
  let count = 0;
  for (const row of rows) {
    if (row.kind !== "message" || row.message.seq <= seq) {
      continue;
    }
    anchorSeq ??= row.message.seq;
    count += 1;
  }
  return { anchorSeq, count };
}
