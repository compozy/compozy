export const presets: Record<string, Record<string, [number, number]>> = {
  Phone: {
    "iPhone SE": [375, 667],
    "iPhone 12 Pro": [390, 844],
    "iPhone 14 Pro Max": [430, 932],
    "Pixel 7": [412, 915],
    "Galaxy S8+": [360, 740],
    "Galaxy S20 Ultra": [412, 915],
    "Galaxy Z Fold 5": [344, 882],
    "iPhone XR": [414, 896],
  },
  Tablet: {
    "iPad Mini": [768, 1024],
    "iPad Air": [820, 1180],
    "iPad Pro": [1024, 1366],
    "Surface Pro 7": [912, 1368],
    "Surface Duo": [540, 720],
  },
  Desktop: {
    Laptop: [1366, 768],
    "MacBook Pro": [1440, 900],
    "Full HD": [1920, 1080],
    "4K": [3840, 2160],
  },
};
