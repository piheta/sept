package desktop

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework Foundation -framework UserNotifications
#import <UserNotifications/UserNotifications.h>

// What a Mac shows in place of a message while previews are turned off. It would say
// "Notification".
static void nameHidden(void) {
	UNNotificationCategory *message = [UNNotificationCategory categoryWithIdentifier:@"message"
		actions:@[] intentIdentifiers:@[] hiddenPreviewsBodyPlaceholder:@"New message"
		options:UNNotificationCategoryOptionNone];
	[[UNUserNotificationCenter currentNotificationCenter]
		setNotificationCategories:[NSSet setWithObject:message]];
}
*/
import "C"

// nameHidden needs an app bundle, like all notifications there.
func nameHidden() { C.nameHidden() }
