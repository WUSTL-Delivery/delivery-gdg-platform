// Where Bear Carts can pick up from and drop off to. Shared by the landing
// page and the robot request form so the two lists never drift apart.

export const pickupSpots = [
  "Corner 17",
  "Beast Craft BBQ",
  "Cafe Bergson",
  "Collins Farm",
  "Fattened Caf",
  "La Joy's Coffee",
  "Subway",
  "Coffee Stamp",
]

// Values match the `coordinates` table names used by /api/orders
export const dropoffLocations = [
  { value: "South 40", label: "South 40" },
  { value: "Olin", label: "Olin Library" },
]
