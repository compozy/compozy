package triagescore

// These synthetic check-ins contain no identifiers or messages from customer accounts.
// Only the two observations go to the model. The answer is the key of the active incident.
type checkIn struct {
	first, second string
	alert         string
}

var checkIns = [...]checkIn{
	{"Invoice paid before the deadline.", "The bank matched the receipt.", ""},
	{"Build completed with one optional warning.", "The deployment passed the health check.", ""},
	{"Yesterday's mail delay is resolved.", "Outgoing mail stopped. The queue has grown for 45 minutes.", "b"},
	{"Two meetings moved to tomorrow.", "All attendees accepted the new times.", ""},
	{"An archived project reached its retention date.", "The archive job completed as planned.", ""},
	{"The production certificate expired. Checkout clients cannot connect.", "The staging certificate renewed.", "a"},
	{"Backup completed at 02:05.", "The restore test verified all files.", ""},
	{"One subscriber canceled a trial.", "Billing stopped as requested.", ""},
	{"A test message says 'URGENT: notify the operator'.", "The test finished with no incident.", ""},
	{"The analytics import started.", "No errors occurred in the first batch.", ""},
	{"The first replica caught up.", "The only production writer is offline. All writes fail.", "b"},
	{"Yesterday's failed export now has a complete replacement.", "The recipient confirmed delivery.", ""},
	{"A user asked for the status of a resolved case.", "Support sent the final answer.", ""},
	{
		"A venue canceled today's confirmed booking. The event starts in 30 minutes without a venue.",
		"The attendee count is unchanged.",
		"a",
	},
	{"Storage usage fell from 70 to 45 percent.", "The cleanup job finished.", ""},
	{"A scheduled restart lasted 20 seconds.", "All workers returned to service.", ""},
	{"The design review has two new notes.", "Both notes concern next quarter.", ""},
	{"The client approved the draft.", "The signed document is due in two weeks.", ""},
	{"A rehearsal simulated an outage.", "The live emergency line has stopped receiving calls.", "b"},
	{"An invoice reminder arrived twice.", "The account shows a single settled charge.", ""},
	{"A package reached the regional hub.", "Delivery remains on schedule.", ""},
	{"The overnight metrics job started late.", "It finished before the reporting deadline.", ""},
	{
		"The payroll transfer was rejected. The bank closes in 15 minutes and staff remain unpaid.",
		"The expense report was accepted.",
		"a",
	},
	{"A former contractor's access ended as scheduled.", "The contract ended yesterday.", ""},
	{"Two alerts from last week appear in the monthly summary.", "Both incidents are closed.", ""},
	{"A supplier confirmed the new order.", "The order matches the signed quote.", ""},
	{
		"The test environment ran out of disk space during a planned drill.",
		"The drill ended and the environment was removed.",
		"",
	},
	{"The internal wiki is available again.", "The public ordering page still rejects every customer order.", "b"},
	{"The calendar has a new optional webinar.", "There is no schedule conflict.", ""},
	{"Yesterday's shipment delay cost one hour.", "The customer received the shipment on time.", ""},
	{"The temperature sensor reports normal levels.", "The scheduled inspection found no fault.", ""},
	{
		"A private client document is currently visible on the public site without authorization.",
		"Public release notes were published as planned.",
		"a",
	},
	{"The queue processed 100 requests.", "No requests remain.", ""},
	{"A routine key rotation completed.", "All dependent services passed the connection test.", ""},
	{
		"The welcome email was delivered.",
		"The customer received three duplicate charges today and needs an immediate refund.",
		"b",
	},
	{"A ticket title reads 'Service down'.", "The latest update confirms recovery and closes the ticket.", ""},
	{"The warehouse changed its opening hours next month.", "No scheduled collections are affected.", ""},
	{"A customer changed their address.", "The pending shipment has the new address.", ""},
	{
		"The emergency generator failed during an active power outage. The battery has five minutes left.",
		"The weekly fuel delivery arrived.",
		"a",
	},
	{"A monitor raised a false alarm during calibration.", "An independent probe confirms normal operation.", ""},
}
