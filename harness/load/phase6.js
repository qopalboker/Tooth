import http from 'k6/http';
import ws from 'k6/ws';
import encoding from 'k6/encoding';
import { check, fail, sleep } from 'k6';
import exec from 'k6/execution';
import { Counter, Gauge, Rate, Trend } from 'k6/metrics';
import { randomBytes } from 'k6/crypto';

const patientOrigin = __ENV.BITA_LOAD_PATIENT_ORIGIN || 'http://bita.localhost:8080';
const staffOrigin = __ENV.BITA_LOAD_STAFF_ORIGIN || 'http://panel.bita.localhost:8080';
const backend = __ENV.BITA_LOAD_BACKEND || '';
const runID = __ENV.BITA_LOAD_RUN || '';
const set = __ENV.BITA_LOAD_SET || 'mixed';
const smoke = __ENV.BITA_LOAD_SMOKE === '1';
const count = set === 'race' ? 100 : smoke ? 6 : 100;
const offset = Number(__ENV.BITA_LOAD_OFFSET);
const timeoutRate = new Rate('bita_http_timeout_rate');
const journey = new Rate('bita_journey_completed');
const openSockets = new Gauge('bita_active_websockets');
const socketACK = new Trend('bita_ws_ack_ms', true);
const raceBatch = new Trend('bita_race_batch_ms', true);
const raceAccepted = new Counter('bita_race_accepted');
const raceConflicts = new Counter('bita_race_conflicts');
const runStats = ['avg', 'min', 'max', 'p(95)', 'p(99)', 'count'];
const peakStart = smoke ? 5000 : 60000;
const peakEnd = peakStart + (smoke ? 20000 : 600000);
const sourceImage = 'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAIAAACQd1PeAAAADElEQVR4nGNQCjAFAAE/AKjVnUqoAAAAAElFTkSuQmCC';
const image = encoding.b64decode(sourceImage);

export const options = {
  hosts: { 'bita.localhost': '127.0.0.1', 'panel.bita.localhost': '127.0.0.1' },
  systemTags: ['status', 'method', 'name', 'scenario', 'expected_response', 'error_code'],
  summaryTrendStats: runStats,
  batch: 100,
  batchPerHost: 100,
  setupTimeout: '5m',
  scenarios: set === 'race' ? {
    race: { executor: 'shared-iterations', vus: 1, iterations: 1, maxDuration: '45s', exec: 'race' },
  } : {
    mixed: {
      executor: 'ramping-vus', startVUs: 0, gracefulRampDown: '20s',
      stages: [
        { duration: smoke ? '5s' : '1m', target: count },
        { duration: smoke ? '20s' : '10m', target: count },
        { duration: smoke ? '5s' : '1m', target: 0 },
      ],
      exec: 'mixed',
    },
  },
  thresholds: set === 'race' ? {
    bita_race_accepted: ['count == 1'],
    bita_race_conflicts: ['count == 99'],
    'checks{process:race}': ['rate == 1'],
  } : {
    'bita_journey_completed': ['rate == 1'],
  },
};

function uuid() {
  const b = new Uint8Array(randomBytes(16));
  b[6] = (b[6] & 15) | 64;
  b[8] = (b[8] & 63) | 128;
  const h = Array.from(b, n => n.toString(16).padStart(2, '0')).join('');
  return `${h.slice(0, 8)}-${h.slice(8, 12)}-${h.slice(12, 16)}-${h.slice(16, 20)}-${h.slice(20)}`;
}

function target(actor, path, operation, status, extra = {}) {
  const headers = { Origin: actor.origin, 'Content-Type': 'application/json', 'Idempotency-Key': uuid() };
  if (actor.cookie) headers.Cookie = actor.cookie;
  if (actor.csrf) headers['X-CSRF-Token'] = actor.csrf;
  if (backend && path.startsWith('/api/')) {
    headers.Host = actor.origin.split('//')[1];
    headers['X-Forwarded-For'] = actor.ip;
  }
  const base = backend && path.startsWith('/api/') ? backend : actor.origin;
  let phase = 'setup';
  if (exec.vu.idInTest) {
    const elapsed = Date.now() - exec.scenario.startTime;
    phase = set === 'race' ? 'race' : elapsed < peakStart ? 'ramp_up' : elapsed < peakEnd ? 'plateau' : 'ramp_down';
  }
  return {
    url: base + path,
    params: {
      headers: { ...headers, ...extra }, jar: new http.CookieJar(),
      redirects: 0, timeout: '10s', responseCallback: http.expectedStatuses(...status),
      tags: { name: operation, phase },
    },
  };
}

function observe(response) {
  timeoutRate.add(response.error_code === 1050);
}

function call(actor, method, path, body, operation, status = 200, extra = {}) {
  const targetRequest = target(actor, path, operation, [status], extra);
  const response = http.request(method, targetRequest.url, body, targetRequest.params);
  observe(response);
  if (!check(response, { [operation]: r => r.status === status })) {
    throw new Error(`${operation} returned HTTP ${response.status} (transport ${response.error_code || 0})`);
  }
  return response;
}

function json(actor, method, path, body, operation, status) {
  return call(actor, method, '/api/v1' + path, body === null ? null : JSON.stringify(body), operation, status).json();
}

function client(origin, index) {
  return { origin, ip: `198.18.${Math.floor(index / 250)}.${index % 250 + 1}` };
}

function loginStaff(actor, username, password) {
  const response = call(actor, 'POST', '/api/v1/staff/session', JSON.stringify({ username, password }), 'staff_login');
  actor.cookie = 'bita_staff_session=' + response.cookies.bita_staff_session[0].value;
  actor.csrf = json(actor, 'GET', '/staff/me', null, 'staff_session').csrf_token;
  return response.json();
}

function loginPatient(actor, mobile) {
  const challenge = json(actor, 'POST', '/public/login/otp', { mobile }, 'otp_send_mock', 202);
  const response = call(actor, 'POST', '/api/v1/public/login/verify', JSON.stringify({
    challenge_id: challenge.challenge_id, otp: __ENV.BITA_LOAD_OTP,
  }), 'otp_verify_mock');
  const login = response.json();
  const session = login.profile_proof ? call(actor, 'POST', '/api/v1/public/login/profile', JSON.stringify({
    proof: login.profile_proof, first_name: 'Synthetic', last_name: 'Fixture',
  }), 'patient_profile_create') : response;
  actor.cookie = 'bita_patient_session=' + session.cookies.bita_patient_session[0].value;
  const me = json(actor, 'GET', '/patient/me', null, 'patient_session');
  actor.csrf = me.csrf_token;
  return me.id;
}

function tehranDate(offsetDays) {
  return new Date(Date.now() + offsetDays * 86400000 + 210 * 60000).toISOString().slice(0, 10);
}

function summarize(actor, fixture) {
  return json(actor, 'POST', '/patient/booking-attempts', {
    eligibility_id: fixture.eligibility, slot_id: fixture.slot, has_booklet: true,
  }, 'booking_summary');
}

export function setup() {
  if (__ENV.BITA_LOAD_SYNTHETIC !== '1' || !/^http:\/\/bita\.localhost:\d{1,5}$/.test(patientOrigin) ||
      !/^http:\/\/panel\.bita\.localhost:\d{1,5}$/.test(staffOrigin) ||
      !/^http:\/\/127\.0\.0\.1:\d{1,5}$/.test(backend) ||
      !['mixed', 'race'].includes(set) || !/^[a-z0-9]{3,16}$/.test(runID) ||
      !Number.isInteger(offset) || offset < 1000 || offset + count > 9900 ||
      !/^\d{6}$/.test(__ENV.BITA_LOAD_OTP || '') || !__ENV.BITA_LOAD_ADMIN || !__ENV.BITA_LOAD_PASSWORD) {
    fail('Provide disposable loopback fixture settings and synthetic accounts. See the Phase 6 runbook.');
  }
  const fixture = client(patientOrigin, 200);
  const draft = json(fixture, 'POST', '/public/consultation-drafts', {}, 'fixture_only_probe', 201);
  if (!draft.draft_credential) fail('Consultation fixtures must be enabled');
  const admin = client(staffOrigin, 201);
  loginStaff(admin, __ENV.BITA_LOAD_ADMIN, __ENV.BITA_LOAD_PASSWORD);
  const gateway = json(admin, 'GET', '/staff/settings/payment-gateways/zibal', null, 'fixture_gateway_settings');
  if (gateway.enabled) fail('Fixture payment gateway must be disabled');

  const password = `Synthetic-${runID}-${uuid()}`;
  function createDoctor(suffix) {
    const username = `qa-load-${runID}-${suffix}`;
    const doctor = json(admin, 'POST', '/staff/accounts', { username, password, role: 'doctor' }, 'fixture_create_doctor', 201);
    return { id: doctor.id, username, password };
  }
  const doctor = createDoctor('doctor');
  const doctorActor = client(staffOrigin, 202);
  loginStaff(doctorActor, doctor.username, password);
  const days = Array.from({ length: set === 'race' ? 1 : Math.ceil(count / 12) }, (_, index) => tehranDate(index + 2));
  const schedule = json(admin, 'GET', '/staff/calendar/schedule', null, 'fixture_read_schedule');
  json(admin, 'PUT', '/staff/calendar/schedule', {
    version: schedule.version, default_duration_minutes: 60, rules: [],
    exceptions: days.map(date => ({ date, windows: [{ start: '08:00', end: '20:00' }] })),
  }, 'fixture_save_schedule');

  const patients = [];
  const staff = {};
  for (let index = 0; index < count; index++) {
    const mobile = '0900000' + (offset + index);
    const actor = client(patientOrigin, index);
    const patient = loginPatient(actor, mobile);
    const consultation = json(actor, 'POST', '/patient/consultations', {
      tooth_selection: 'unknown', tooth_ids: [], issue_type: 'tooth_pain',
      description: '', consented: true, consent_version: 'consultation-v1', consent_locale: 'en',
    }, 'fixture_create_consultation', 201);
    const conversation = consultation.conversation_id;
    const eligible = json(doctorActor, 'PUT', `/staff/conversations/${conversation}/visit-eligibility`, {
      version: 1, doctor_id: doctor.id,
    }, 'fixture_allow_visit');
    const day = days[set === 'race' ? 0 : Math.floor(index / 12)];
    const hour = 8 + (set === 'race' ? 0 : index % 12);
    const slot = `${day}T${String(hour).padStart(2, '0')}:00:00+03:30`;
    const fixture = { conversation, eligibility: eligible.id, slot, mobile, patient, day };
    if (set === 'race') {
      fixture.actor = actor;
      fixture.summary = summarize(actor, fixture).id;
    } else if (index % 5 === 4) {
      staff[index] = createDoctor(`staff-${index}`);
    }
    patients.push(fixture);
  }
  if (set === 'mixed') sleep(31); // Respect the fixture OTP resend window before VUs log in.
  return { patients, staff };
}

let session;
let booked = false;
let mediaID;
let active = 0;

function socketJourney(actor, role, conversation, attachments) {
  const origin = actor.origin.replace('http:', 'ws:');
  const route = `/api/v1/${role}/ws`;
  const join = uuid();
  const message = uuid();
  let opened = false;
  let acknowledged = false;
  let started;
  const response = ws.connect(origin + route, {
    headers: { Origin: actor.origin, Cookie: actor.cookie }, jar: new http.CookieJar(),
    tags: { name: `${role}_websocket` },
  }, socket => {
    socket.on('open', () => {
      opened = true;
      openSockets.add(++active, { vu: String(exec.vu.idInTest) });
      socket.send(JSON.stringify({ type: 'subscribe', command_id: join, topic: 'conversation', resource_id: conversation }));
    });
    socket.on('message', raw => {
      const frame = JSON.parse(raw);
      if (frame.type !== 'ack' || frame.error) return;
      if (frame.command_id === join) {
        started = Date.now();
        socket.send(JSON.stringify({
          type: 'message.send', command_id: message, conversation_id: conversation,
          data: { client_message_id: message, body: 'Synthetic load message', attachment_ids: attachments },
        }));
      } else if (frame.command_id === message && frame.data?.message_id) {
        acknowledged = true;
        socketACK.add(Date.now() - started, { role });
      }
    });
    socket.setTimeout(() => socket.close(), 8000);
  });
  if (opened) openSockets.add(--active, { vu: String(exec.vu.idInTest) });
  if (!check(response, { 'websocket upgraded and message committed': r => r?.status === 101 && acknowledged })) {
    throw new Error(`${role} WebSocket did not acknowledge a committed message (HTTP ${response?.status || 0})`);
  }
}

export function mixed(data) {
  const index = exec.vu.idInTest - 1;
  const staff = data.staff[index];
  const fixture = data.patients[index];
  let completed = false;
  try {
    if (!session) {
      if (staff) {
        const actor = client(staffOrigin, index);
        loginStaff(actor, staff.username, staff.password);
        session = actor;
      } else {
        const actor = client(patientOrigin, index + 300);
        loginPatient(actor, fixture.mobile);
        session = actor;
      }
    }
    const attachments = [];
    if (staff) {
      call(session, 'GET', '/en/requests', null, 'staff_requests_page');
      json(session, 'GET', `/staff/patients/${fixture.patient}`, null, 'staff_patient_record');
      json(session, 'GET', `/staff/patients/${fixture.patient}/timeline`, null, 'staff_patient_history');
      json(session, 'GET', '/staff/appointment-requests', null, 'staff_requests_queue');
    } else {
      call(session, 'GET', '/en/portal/requests', null, 'patient_requests_page');
      json(session, 'GET', '/patient/appointment-requests', null, 'patient_history');
      const to = new Date(Date.parse(fixture.day) + 86400000).toISOString().slice(0, 10);
      json(session, 'GET', `/patient/visit-eligibilities/${fixture.eligibility}/slots?from=${fixture.day}&to=${to}`, null, 'patient_available_slots');
      if (!booked) {
        const summary = summarize(session, fixture);
        const booking = json(session, 'POST', `/patient/booking-attempts/${summary.id}/finalize`, {}, 'booking_submit');
        if (booking.status !== 'pending_review') throw new Error('Booking did not enter the staff queue');
        booked = true;
      }
      if (!mediaID || exec.vu.iterationInScenario % 3 === 0) {
        const upload = json(session, 'POST', `/patient/conversations/${fixture.conversation}/uploads`, {
          filename: 'synthetic.png', byte_size: image.byteLength, mime_hint: 'image/png', purpose: 'message',
        }, 'file_grant', 201);
        call(session, 'PUT', upload.content_url, image, 'file_upload', 202, { 'Content-Type': 'image/png' });
        attachments.push(upload.upload_id);
        mediaID = upload.upload_id;
      }
    }
    const role = staff ? 'staff' : 'patient';
    socketJourney(session, role, fixture.conversation, attachments);
    json(session, 'GET', `/${role}/conversations/${fixture.conversation}/messages`, null, 'message_history');
    if (!staff && mediaID) {
      const response = call(session, 'GET', `/api/v1/patient/attachments/${mediaID}/content`, null, 'private_file_read', 200);
      if (response.body.length === 0 || !response.headers['Content-Type']?.startsWith('image/png')) {
        throw new Error('Private file does not match the fixture type');
      }
    }
    completed = true;
  } finally {
    journey.add(completed);
  }
}

export function race(data) {
  const requests = data.patients.map(({ actor, summary }) => {
    const request = target(actor, `/api/v1/patient/booking-attempts/${summary}/finalize`, 'shared_slot_finalize', [200, 409]);
    return { method: 'POST', url: request.url, body: '{}', params: request.params };
  });
  const started = Date.now();
  const results = http.batch(requests);
  raceBatch.add(Date.now() - started);
  for (const response of results) {
    observe(response);
    const success = response.status === 200 && response.json('status') === 'pending_review' && !!response.json('appointment_request_id');
    const conflict = response.status === 409 && response.json('error.code') === 'idempotency_conflict';
    raceAccepted.add(Number(success));
    raceConflicts.add(Number(conflict));
    check(response, { 'valid reservation or capacity conflict': () => success || conflict }, { process: 'race' });
  }
}

export function handleSummary(data) {
  const output = __ENV.BITA_LOAD_SUMMARY || `phase6-${set}-summary.json`;
  return { [output]: JSON.stringify(data, null, 2) + '\n' };
}
