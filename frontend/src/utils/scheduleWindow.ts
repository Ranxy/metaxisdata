/**
 * The quiet-hours schedule as the settings form edits it.
 *
 * A recurring window is a pair of `HH:mm` clock times; a maintenance window is a
 * pair of `datetime-local` values, which are local wall-clock strings with no
 * zone. These helpers used to be private functions in a 2,400-line view, so
 * neither the local-time round trip nor the invalid-input fallbacks could be
 * tested without mounting it.
 */

import {
  type Timestamp,
  timestampDate,
  timestampFromDate,
} from "@bufbuild/protobuf/wkt";

/** A 24-hour `HH:mm` clock time, the shape a quiet window's start and end take. */
export const HHMM_RE = /^([01]\d|2[0-3]):[0-5]\d$/;

function pad2(value: number): string {
  return String(value).padStart(2, "0");
}

/** A Timestamp as the `YYYY-MM-DDTHH:mm` value a datetime-local input takes. */
export function toLocalDateTimeInput(value?: Timestamp): string {
  if (!value) {
    return "";
  }
  const date = timestampDate(value);
  if (Number.isNaN(date.getTime())) {
    return "";
  }
  const day = `${date.getFullYear()}-${pad2(date.getMonth() + 1)}-${pad2(
    date.getDate()
  )}`;
  return `${day}T${pad2(date.getHours())}:${pad2(date.getMinutes())}`;
}

/** A `YYYY-MM-DDTHH:mm` value, read as local time, as a Timestamp. */
export function fromLocalDateTimeInput(value: string): Timestamp | undefined {
  if (!value) {
    return undefined;
  }
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) {
    return undefined;
  }
  return timestampFromDate(date);
}
