# MRIDE privacy policy draft

Unreviewed draft for the operator and legal counsel. Confirm the responsible organization, privacy contact, retention periods, and provider settings before publication.

## What MRIDE collects and uses

MRIDE helps eligible institute staff offer or join rides. We use your institute email and name to identify your account and verify eligibility. We store a password hash and verification records to secure sign-in. Providing a phone number is optional. It can be verified by SMS and shared with confirmed co-travellers as described below.

If you choose to upload a profile photo, MRIDE processes it for display on your profile and permitted ride or chat surfaces. When you add a saved place, provide a location, search for a ride, or publish a route, MRIDE uses the associated addresses, coordinates, and reservation details to help match and coordinate travel. Ride and chat records can include information you provide about other people.

MRIDE stores chat messages, delivery and read records, and notification preferences so members can coordinate and receive updates. If you register a device for notifications, we store its push token, platform, and available installation ID. We use connection and request records for service operation, troubleshooting, and abuse prevention.

Driver verification can involve a licence, a vehicle registration certificate, and insurance documents. Uploaded files may contain document numbers, images, names, addresses, or dates of birth. They are stored in a private document bucket. MRIDE stores submitted document numbers in encrypted form and uses automated checks and authorized review to evaluate them. Passengers receive the permitted vehicle and verification summary.

## Phone sharing on one-off rides

The driver can see the phone numbers of active passengers on their ride. Each active passenger can see the driver's phone number. Browsers, former passengers, and other passengers on the same ride are excluded from that sharing. Phone sharing ends when a passenger leaves or the ride is completed, cancelled, or expired. Ride events and request logs exclude phone numbers.

## Service providers

| Provider | How MRIDE uses it |
|---|---|
| Resend | Sends verification or recovery email to the member's email address. |
| Twilio | Delivers optional SMS verification to the supplied phone number. |
| Firebase Cloud Messaging | Delivers notifications using device tokens and the information needed to display or open an alert. |
| Amazon Web Services | Stores processed avatars and private driver files in separate S3 buckets. |
| Google Maps | Geocodes addresses supplied for rides and recurring rides. |
| DigitalOcean | Hosts the API, PostgreSQL, and associated operational data and backups configured by the operator. |

The operator should confirm provider agreements, hosting locations and retention settings before publishing this policy.

## Retention and account deletion

The [data inventory](data-inventory.md) records automated cleanup and retention decisions awaiting approval. For example, login challenges have a limited validity period, old push tokens are removed by scheduled cleanup, and the optional local PostgreSQL backup script keeps its archives for 14 days. Backup and provider copies follow their configured retention periods.

You can request account deletion in the app through the authenticated account settings flow. The server confirms the current password, revokes sessions, releases your joined seats, and cancels upcoming trips you offer. Your profile becomes an anonymous tombstone to preserve shared record integrity. The server removes your saved places, notification inbox, device registrations and driver verification records, and queues uploads for deletion. Messages you wrote are replaced with a tombstone where shared threads are retained. Shared trip history and a minimal deletion audit can remain. Backup copies age out under their retention policy. The operator should apply any required deletion reconciliation before using an old backup to restore service.

## Access, correction, and questions

Members can view or update profile details in the app and use the account deletion flow. For a copy of personal data, correction requests, or a privacy complaint, contact the MRIDE operator through the approved institute privacy contact **[operator to supply]**. The operator and legal reviewer should confirm identity-verification procedures and the process for access, correction, erasure, and grievance requests before publishing this draft. [Digital Personal Data Protection Act, 2023, sections 11–13](https://www.indiacode.nic.in/bitstream/123456789/22037/1/a2023-22.pdf#page=13)
