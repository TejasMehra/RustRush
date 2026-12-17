package examples

import "embed"

// AssessmentDemos contains only the original-language assessment examples.
//
//go:embed assessment-invoices/workload.py assessment-invoices/app/__init__.py assessment-invoices/app/invoices.py assessment-invoices/data/amounts.json assessment-records/workload.py assessment-records/app/__init__.py assessment-records/app/transactions.py assessment-records/data/amounts.json assessment-javascript/package.json assessment-javascript/invoice/total.js assessment-javascript/data/amounts.json assessment-typescript/invoice/total.ts assessment-typescript/data/amounts.json
var AssessmentDemos embed.FS
