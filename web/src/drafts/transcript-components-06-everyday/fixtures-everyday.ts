/**
 * Everyday & travel/logistics fixtures for Screen 06 (`weather`, `calendar-today`,
 * `package-tracking`, `restaurant-picks`). Anchored on Wednesday, 2026-12-09 in Lisbon (WET).
 * All photos and avatars are bundled locally — zero remote image fetches.
 */
import danielImg from "../transcript-components-shared/assets/assignee-daniel.jpg";
import elenaImg from "../transcript-components-shared/assets/assignee-elena.jpg";
import marcusImg from "../transcript-components-shared/assets/person-marcus.jpg";
import priyaImg from "../transcript-components-shared/assets/person-priya.jpg";
import sofiaImg from "../transcript-components-shared/assets/person-sofia.jpg";
import bairoImg from "../transcript-components-shared/assets/restaurant-bairo.jpg";
import cantinhoImg from "../transcript-components-shared/assets/restaurant-cantinho.jpg";
import pradoImg from "../transcript-components-shared/assets/restaurant-prado.jpg";
import tabernaImg from "../transcript-components-shared/assets/restaurant-taberna.jpg";
import type { ComponentProvenance, TranscriptBlock } from "../transcript-components-shared/types";

export const WEATHER_PROVENANCE: ComponentProvenance = {
  extensionId: "weather",
  extensionTitle: "Weather",
  extensionVersion: "0.2.4",
  status: "active",
  componentId: "ext.weather.forecast_card",
  description: "Current conditions, hourly curves, and 7-day forecasts for any location.",
  sourceUrl: "https://weather.example/lisbon",
  sourceLabel: "Weather",
};

export const CALENDAR_PROVENANCE: ComponentProvenance = {
  extensionId: "calendar",
  extensionTitle: "Calendar",
  extensionVersion: "0.8.0",
  status: "active",
  componentId: "ext.calendar.day_agenda",
  description: "Inspect daily events, attendee lists, and open focus blocks.",
  sourceUrl: "https://calendar.google.com/calendar/r/day/2026/12/9",
  sourceLabel: "Calendar",
};

export const SHIPPING_PROVENANCE: ComponentProvenance = {
  extensionId: "shipping",
  extensionTitle: "DHL Express",
  extensionVersion: "0.3.2",
  status: "active",
  componentId: "ext.shipping.tracker",
  description: "Track courier milestones, customs clearance, and delivery windows.",
  sourceUrl: "https://www.dhl.com/en/express/tracking.html?AWB=JD0146000094821",
  sourceLabel: "DHL",
};

export const PLACES_PROVENANCE: ComponentProvenance = {
  extensionId: "places",
  extensionTitle: "Places",
  extensionVersion: "0.4.0",
  status: "active",
  componentId: "ext.places.venue_grid",
  description: "Search nearby restaurants, hours, table availability, and walking distance.",
  sourceUrl: "https://maps.example/search/chiado-lisbon-dinner",
  sourceLabel: "Maps",
};

/** State 1 (`weather`): Hero 21 °C + sun icon + 24 h area curve + 7-day forecast strip. */
export const WEATHER_LISBON_BLOCK: TranscriptBlock = {
  block: "v1",
  footer: "From Weather",
  root: {
    type: "card",
    props: {
      icon: "weather",
      title: "Lisbon, Portugal",
      subtitle: "Wed, Dec 9 · 12:30 WET · wind 11 km/h NW · UV 3",
      badge: { label: "Clear", tone: "neutral" },
    },
    children: [
      {
        type: "stat",
        props: {
          label: "Current temperature",
          icon: "sun",
          value: 21,
          format: "temp:C",
          size: "hero",
          caption: "Sunny · feels like 20° · humidity 52%",
        },
      },
      {
        type: "chart",
        props: {
          kind: "area",
          labels: ["12:00", "15:00", "18:00", "21:00", "00:00", "03:00", "06:00", "09:00"],
          tooltipLabels: [
            "Today 12:00",
            "Today 15:00",
            "Today 18:00",
            "Today 21:00",
            "Thu 00:00",
            "Thu 03:00",
            "Thu 06:00",
            "Thu 09:00",
          ],
          series: [{ label: "Temp", values: [21, 22, 18, 15, 13, 12, 12, 16] }],
          format: "temp:C",
          zero: false,
          height: 116,
          caption: "Next 24 hours (°C)",
        },
      },
      {
        type: "list",
        props: {
          items: [
            {
              id: "d-wed",
              title: "Today · Wed Dec 9",
              subtitle: "Sunny",
              lead: { kind: "icon", icon: "sun", tone: "warning" },
              trailing: { text: "22° / 12°" },
            },
            {
              id: "d-thu",
              title: "Thu Dec 10",
              subtitle: "Mostly sunny",
              lead: { kind: "icon", icon: "sun", tone: "neutral" },
              trailing: { text: "20° / 11°" },
            },
            {
              id: "d-fri",
              title: "Fri Dec 11",
              subtitle: "Partly cloudy",
              lead: { kind: "icon", icon: "sun", tone: "neutral" },
              trailing: { text: "19° / 12°" },
            },
            {
              id: "d-sat",
              title: "Sat Dec 12",
              subtitle: "Light Atlantic breeze",
              lead: { kind: "icon", icon: "compass", tone: "neutral" },
              trailing: { text: "18° / 11°" },
            },
            {
              id: "d-sun",
              title: "Sun Dec 13",
              subtitle: "Clear sky",
              lead: { kind: "icon", icon: "sun", tone: "neutral" },
              trailing: { text: "20° / 12°" },
            },
            {
              id: "d-mon",
              title: "Mon Dec 14",
              subtitle: "Scattered clouds",
              lead: { kind: "icon", icon: "moon", tone: "neutral" },
              trailing: { text: "17° / 10°" },
            },
            {
              id: "d-tue",
              title: "Tue Dec 15",
              subtitle: "Sunny",
              lead: { kind: "icon", icon: "sun", tone: "neutral" },
              trailing: { text: "19° / 11°" },
            },
          ],
        },
      },
    ],
  },
};

/** State 2 (`calendar-today`): Wed Dec 9 agenda with current marker and bundled avatars. */
export const CALENDAR_TODAY_BLOCK: TranscriptBlock = {
  block: "v1",
  footer: "From Calendar",
  root: {
    type: "card",
    props: {
      icon: "calendar",
      title: "Wednesday, Dec 9",
      subtitle: "Lisbon (WET) · 4 events · 2h 30m scheduled",
      badge: { label: "1 in progress", tone: "info" },
    },
    children: [
      {
        type: "timeline",
        props: {
          variant: "agenda",
          entries: [
            {
              id: "ev-1",
              time: "09:30",
              end: "10:00",
              title: "Design critique — mobile nav",
              detail: "Room Baixa · Figma deck linked",
              state: "done",
              tag: "Design",
              avatars: [
                { name: "Sofia Mendes", image: sofiaImg },
                { name: "Elena Vasquez", image: elenaImg },
              ],
            },
            {
              id: "ev-2",
              time: "12:15",
              end: "13:00",
              title: "Q4 pipeline review",
              detail: "Google Meet · slides ready",
              state: "current",
              tag: { label: "Sales", tone: "info" },
              avatars: [
                { name: "Marcus Okafor", image: marcusImg },
                { name: "Priya Nair", image: priyaImg },
                { name: "Daniel Park", image: danielImg },
              ],
            },
            {
              id: "ev-3",
              time: "15:00",
              end: "15:45",
              title: "1:1 with Priya Nair",
              detail: "Zoom · Q1 roadmap draft",
              state: "upcoming",
              tag: "Team",
              avatars: [{ name: "Priya Nair", image: priyaImg }],
            },
            {
              id: "ev-4",
              time: "17:30",
              end: "18:00",
              title: "Dentist appointment",
              detail: "Av. da Liberdade 144",
              state: "upcoming",
              tag: "Personal",
            },
          ],
        },
      },
    ],
  },
};

/** State 3 (`package-tracking`): Progress meter + step trail. */
export const PACKAGE_TRACKING_BLOCK: TranscriptBlock = {
  block: "v1",
  footer: "From DHL Express",
  root: {
    type: "card",
    props: {
      icon: "shipping",
      title: "DHL Express · JD0146000094821",
      subtitle: "Keychron Q1 Pro keyboard · Eindhoven → Lisbon · ETA today 16:00–18:00",
      badge: { label: "Out for delivery", tone: "info" },
    },
    children: [
      {
        type: "progress",
        props: {
          value: 0.8,
          label: "Step 4 of 5 · Out for delivery in Lisbon",
          caption: "Signature required at reception",
          tone: "info",
        },
      },
      {
        type: "timeline",
        props: {
          variant: "steps",
          entries: [
            {
              id: "pkg-1",
              time: "Dec 6 · 14:22",
              title: "Order picked up",
              detail: "Eindhoven fulfillment hub, NL",
              state: "done",
            },
            {
              id: "pkg-2",
              time: "Dec 7 · 21:08",
              title: "Cleared EU transit hub",
              detail: "Leipzig sorting center, DE",
              state: "done",
            },
            {
              id: "pkg-3",
              time: "Dec 9 · 06:44",
              title: "Arrived at local facility",
              detail: "Lisboa Prior Velho depot, PT",
              state: "done",
            },
            {
              id: "pkg-4",
              time: "Dec 9 · 09:15",
              title: "Out for delivery",
              detail: "Courier van #14 · Chiado route",
              state: "current",
            },
            {
              id: "pkg-5",
              time: "Est. 16:00–18:00",
              title: "Delivered",
              detail: "Rua Garrett 62, Lisboa",
              state: "upcoming",
            },
          ],
        },
      },
    ],
  },
};

/** State 7 (`restaurant-picks`): 3-column gallery grid + "1 more" expansion (bundled local photos). */
export const RESTAURANT_PICKS_BLOCK: TranscriptBlock = {
  block: "v1",
  footer: "From Places",
  root: {
    type: "card",
    props: {
      icon: "places",
      title: "Dinner near Chiado tonight",
      subtitle: "Wed, Dec 9 · party of 4 · open after 20:00 · within 600 m",
      badge: { label: "4 matches", tone: "neutral" },
    },
    children: [
      {
        type: "gallery",
        props: {
          columns: 3,
          max: 3,
          items: [
            {
              id: "taberna",
              image: tabernaImg,
              alt: "Grilled octopus and sourdough petiscos at Taberna da Rua das Flores",
              title: "Taberna da Rua das Flores",
              subtitle: "Seasonal petiscos on a daily chalkboard menu",
              badge: { label: "4.8", tone: "success" },
              meta: ["€€", "3 min walk", "Walk-in 19:30"],
              href: "https://maps.example/lisbon/taberna-rua-das-flores",
            },
            {
              id: "prado",
              image: pradoImg,
              alt: "Modern farm-to-table dining room and stoneware dish at Prado Lisbon",
              title: "Prado",
              subtitle: "Farm-to-table Portuguese plates and natural wines",
              badge: { label: "4.7", tone: "success" },
              meta: ["€€€", "7 min walk", "Table 20:30"],
              href: "https://maps.example/lisbon/prado",
            },
            {
              id: "cantinho",
              image: cantinhoImg,
              alt: "Vaulted plaster arches and candlelit tables at Cantinho do Avillez",
              title: "Cantinho do Avillez",
              subtitle: "Relaxed Chiado bistro with classic sharing dishes",
              badge: { label: "4.6", tone: "neutral" },
              meta: ["€€€", "2 min walk", "Table 20:00"],
              href: "https://maps.example/lisbon/cantinho-do-avillez",
            },
            {
              id: "bairo",
              image: bairoImg,
              alt: "Seared sea bass and clams plated at Bairro do Avillez Pateo",
              title: "Bairro do Avillez · Páteo",
              subtitle: "Courtyard seafood and wood-fired Atlantic fish",
              badge: { label: "4.6", tone: "neutral" },
              meta: ["€€€", "4 min walk", "Table 21:00"],
              href: "https://maps.example/lisbon/bairro-do-avillez",
            },
          ],
        },
      },
    ],
  },
};
