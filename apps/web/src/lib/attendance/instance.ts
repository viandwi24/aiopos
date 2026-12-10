import { makeApiClient } from "../api/client.js";
import { session } from "../api/session.svelte.js";
import { AttendanceApi } from "./api.js";

/** The one client of the module's admin pages. */
export const attendanceApi = new AttendanceApi(makeApiClient(), () => session.businessId);
