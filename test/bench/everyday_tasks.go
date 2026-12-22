package main

// everydayTasks are the tasks a manifest may name as everyday:ID, each
// beside others of its kind: everyday_money.go, everyday_records.go,
// everyday_writing.go and everyday_office.go. A new one needs its cases in
// everyday_test.go: a solution its grader takes and wrong results it does not.
var everydayTasks = []everydayTask{
	unpaidInvoices, bankReconcile, chairQuotes, marchBudget,
	addressBook, downloadsFolder, ordersSplit, visitsReport,
	meetingNotes, renewalLetters, leavePolicy, footbridgeReport,
	weeklyPay, stockCount, clientAgreement,
}
