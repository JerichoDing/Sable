//go:build darwin && cgo

#import <Foundation/Foundation.h>
#import <EventKit/EventKit.h>
#include <stdlib.h>
#include <string.h>

extern void sableEventKitStoreChanged(void);

static EKEventStore *sableSharedEventStore(void) {
    static EKEventStore *store = nil;
    static dispatch_once_t onceToken;
    dispatch_once(&onceToken, ^{
        store = [[EKEventStore alloc] init];
    });
    return store;
}

static char *sableCopyCString(NSString *s) {
    if (!s) return strdup("");
    const char *utf8 = [s UTF8String];
    return strdup(utf8 ? utf8 : "");
}

static char *sableJSONResult(id obj, NSError *err) {
    NSMutableDictionary *root = [NSMutableDictionary dictionary];
    if (err) {
        root[@"error"] = err.localizedDescription ?: @"EventKit error";
    } else if (obj) {
        root[@"data"] = obj;
    }
    NSData *data = [NSJSONSerialization dataWithJSONObject:root options:0 error:nil];
    if (!data) {
        return strdup("{\"error\":\"json serialization failed\"}");
    }
    NSString *str = [[NSString alloc] initWithData:data encoding:NSUTF8StringEncoding];
    return sableCopyCString(str);
}

static EKEntityType sableEntityType(const char *kind) {
    if (kind && strcmp(kind, "reminder") == 0) {
        return EKEntityTypeReminder;
    }
    return EKEntityTypeEvent;
}

static NSString *sableAuthStatusString(EKAuthorizationStatus st) {
    switch (st) {
        case EKAuthorizationStatusNotDetermined: return @"not_determined";
        case EKAuthorizationStatusRestricted: return @"restricted";
        case EKAuthorizationStatusDenied: return @"denied";
        case EKAuthorizationStatusFullAccess: return @"full_access";
        case EKAuthorizationStatusWriteOnly: return @"write_only";
        default: return @"not_determined";
    }
}

char *sable_ek_auth_status(const char *kind) {
    @autoreleasepool {
        EKAuthorizationStatus st = [EKEventStore authorizationStatusForEntityType:sableEntityType(kind)];
        return sableCopyCString(sableAuthStatusString(st));
    }
}

char *sable_ek_request_access(const char *kind, int timeout_ms) {
    @autoreleasepool {
        EKEventStore *store = sableSharedEventStore();
        EKEntityType et = sableEntityType(kind);
        dispatch_semaphore_t sem = dispatch_semaphore_create(0);
        __block NSError *reqErr = nil;

        void (^completion)(BOOL, NSError *) = ^(BOOL granted, NSError *error) {
            (void)granted;
            reqErr = error;
            dispatch_semaphore_signal(sem);
        };

        if (et == EKEntityTypeReminder) {
            if (@available(macOS 14.0, *)) {
                [store requestFullAccessToRemindersWithCompletion:completion];
            } else {
                [store requestAccessToEntityType:et completion:completion];
            }
        } else {
            if (@available(macOS 14.0, *)) {
                [store requestFullAccessToEventsWithCompletion:completion];
            } else {
                [store requestAccessToEntityType:et completion:completion];
            }
        }

        int64_t waitNs = (int64_t)(timeout_ms > 0 ? timeout_ms : 12000) * NSEC_PER_MSEC;
        if (dispatch_semaphore_wait(sem, dispatch_time(DISPATCH_TIME_NOW, waitNs)) != 0) {
            return sableJSONResult(nil, [NSError errorWithDomain:@"SableEventKit" code:1 userInfo:@{NSLocalizedDescriptionKey: @"EventKit authorization request timed out"}]);
        }
        EKAuthorizationStatus st = [EKEventStore authorizationStatusForEntityType:et];
        if (reqErr) {
            return sableJSONResult(nil, reqErr);
        }
        return sableJSONResult(@{@"status": sableAuthStatusString(st)}, nil);
    }
}

static NSString *sableHexColorFromCGColor(CGColorRef cg) {
    if (!cg) return @"";
    size_t count = CGColorGetNumberOfComponents(cg);
    const CGFloat *c = CGColorGetComponents(cg);
    if (!c || count < 3) return @"";
    int r = (int)(c[0] * 255.0 + 0.5);
    int g = (int)(c[1] * 255.0 + 0.5);
    int b = (int)(c[2] * 255.0 + 0.5);
    return [NSString stringWithFormat:@"#%02X%02X%02X", r, g, b];
}

char *sable_ek_list_targets(const char *kind, int writable_only) {
    @autoreleasepool {
        EKEventStore *store = sableSharedEventStore();
        EKEntityType et = sableEntityType(kind);
        NSArray<EKCalendar *> *cals = [store calendarsForEntityType:et];
        NSMutableArray *out = [NSMutableArray arrayWithCapacity:cals.count];
        for (EKCalendar *cal in cals) {
            BOOL writable = cal.allowsContentModifications;
            if (writable_only && !writable) continue;
            [out addObject:@{
                @"id": cal.calendarIdentifier ?: @"",
                @"title": cal.title ?: @"",
                @"color": sableHexColorFromCGColor(cal.CGColor),
                @"writable": @(writable),
                @"source": cal.source.title ?: @""
            }];
        }
        return sableJSONResult(out, nil);
    }
}

static NSString *sablePriorityFromEK(NSInteger p) {
    if (p >= 1 && p <= 4) return @"high";
    if (p >= 6 && p <= 9) return @"low";
    return @"medium";
}

static NSInteger sableEKPriority(NSString *p) {
    if ([p isEqualToString:@"high"]) return 1;
    if ([p isEqualToString:@"low"]) return 9;
    return 5;
}

static long long sableDateToMS(NSDate *d) {
    if (!d) return 0;
    return (long long)llround([d timeIntervalSince1970] * 1000.0);
}

static NSDate *sableDateFromMS(long long ms) {
    return [NSDate dateWithTimeIntervalSince1970:((double)ms) / 1000.0];
}

char *sable_ek_list_items(const char *kind, const char *target_id, long long from_ms, long long to_ms) {
    @autoreleasepool {
        EKEventStore *store = sableSharedEventStore();
        NSString *tid = target_id ? [NSString stringWithUTF8String:target_id] : @"";
        EKCalendar *cal = tid.length > 0 ? [store calendarWithIdentifier:tid] : nil;
        NSArray<EKCalendar *> *cals = cal ? @[cal] : nil;
        NSMutableArray *out = [NSMutableArray array];

        if (kind && strcmp(kind, "reminder") == 0) {
            NSPredicate *pred = [store predicateForRemindersInCalendars:cals];
            dispatch_semaphore_t sem = dispatch_semaphore_create(0);
            __block NSArray<EKReminder *> *rems = nil;
            [store fetchRemindersMatchingPredicate:pred completion:^(NSArray<EKReminder *> *reminders) {
                rems = reminders;
                dispatch_semaphore_signal(sem);
            }];
            dispatch_semaphore_wait(sem, dispatch_time(DISPATCH_TIME_NOW, 12LL * NSEC_PER_SEC));
            NSCalendar *greg = [NSCalendar currentCalendar];
            for (EKReminder *r in rems) {
                NSMutableDictionary *d = [NSMutableDictionary dictionary];
                d[@"externalId"] = r.calendarItemIdentifier ?: @"";
                d[@"targetId"] = r.calendar.calendarIdentifier ?: @"";
                d[@"kind"] = @"reminder";
                d[@"title"] = r.title ?: @"";
                d[@"notes"] = r.notes ?: @"";
                d[@"completed"] = @(r.completed);
                d[@"priority"] = sablePriorityFromEK(r.priority);
                if (r.dueDateComponents) {
                    NSDate *due = [greg dateFromComponents:r.dueDateComponents];
                    if (due) d[@"dueAt"] = @(sableDateToMS(due));
                }
                long long modMS = sableDateToMS(r.lastModifiedDate ?: r.creationDate);
                d[@"updatedAtMs"] = @(modMS);
                d[@"etag"] = [NSString stringWithFormat:@"%lld", modMS];
                [out addObject:d];
            }
            return sableJSONResult(out, nil);
        }

        NSDate *start = sableDateFromMS(from_ms);
        NSDate *end = sableDateFromMS(to_ms);
        NSPredicate *pred = [store predicateForEventsWithStartDate:start endDate:end calendars:cals];
        NSArray<EKEvent *> *events = [store eventsMatchingPredicate:pred];
        for (EKEvent *ev in events) {
            NSMutableDictionary *d = [NSMutableDictionary dictionary];
            d[@"externalId"] = ev.eventIdentifier ?: @"";
            d[@"targetId"] = ev.calendar.calendarIdentifier ?: @"";
            d[@"kind"] = @"calendar";
            d[@"title"] = ev.title ?: @"";
            d[@"notes"] = ev.notes ?: @"";
            d[@"startAt"] = @(sableDateToMS(ev.startDate));
            if (ev.endDate) d[@"endAt"] = @(sableDateToMS(ev.endDate));
            d[@"allDay"] = @(ev.allDay);
            long long modMS = sableDateToMS(ev.lastModifiedDate ?: ev.creationDate);
            d[@"updatedAtMs"] = @(modMS);
            d[@"etag"] = [NSString stringWithFormat:@"%lld", modMS];
            [out addObject:d];
        }
        return sableJSONResult(out, nil);
    }
}

char *sable_ek_upsert_item(const char *json_payload) {
    @autoreleasepool {
        if (!json_payload) {
            return sableJSONResult(nil, [NSError errorWithDomain:@"SableEventKit" code:2 userInfo:@{NSLocalizedDescriptionKey: @"empty payload"}]);
        }
        NSData *data = [NSData dataWithBytes:json_payload length:strlen(json_payload)];
        NSError *parseErr = nil;
        NSDictionary *in = [NSJSONSerialization JSONObjectWithData:data options:0 error:&parseErr];
        if (![in isKindOfClass:[NSDictionary class]]) {
            return sableJSONResult(nil, parseErr ?: [NSError errorWithDomain:@"SableEventKit" code:2 userInfo:@{NSLocalizedDescriptionKey: @"invalid json"}]);
        }
        EKEventStore *store = sableSharedEventStore();
        NSString *kind = in[@"kind"] ?: @"calendar";
        NSString *targetId = in[@"targetId"] ?: @"";
        NSString *externalId = in[@"externalId"] ?: @"";
        EKCalendar *cal = targetId.length > 0 ? [store calendarWithIdentifier:targetId] : nil;

        if ([kind isEqualToString:@"reminder"]) {
            EKReminder *r = nil;
            if (externalId.length > 0) {
                EKCalendarItem *item = [store calendarItemWithIdentifier:externalId];
                if ([item isKindOfClass:[EKReminder class]]) r = (EKReminder *)item;
            }
            if (!r) {
                r = [EKReminder reminderWithEventStore:store];
                r.calendar = cal ?: [store defaultCalendarForNewReminders];
            }
            r.title = in[@"title"] ?: @"";
            r.notes = in[@"notes"] ?: @"";
            r.completed = [in[@"completed"] boolValue];
            r.priority = sableEKPriority(in[@"priority"] ?: @"medium");
            NSNumber *dueNum = in[@"dueAt"];
            if (dueNum && ![dueNum isKindOfClass:[NSNull class]]) {
                NSDate *due = sableDateFromMS([dueNum longLongValue]);
                NSCalendar *greg = [NSCalendar currentCalendar];
                r.dueDateComponents = [greg components:(NSCalendarUnitYear|NSCalendarUnitMonth|NSCalendarUnitDay|NSCalendarUnitHour|NSCalendarUnitMinute) fromDate:due];
            } else {
                r.dueDateComponents = nil;
            }
            NSError *saveErr = nil;
            if (![store saveReminder:r commit:YES error:&saveErr]) {
                return sableJSONResult(nil, saveErr);
            }
            long long modMS = sableDateToMS(r.lastModifiedDate ?: [NSDate date]);
            return sableJSONResult(@{
                @"externalId": r.calendarItemIdentifier ?: @"",
                @"targetId": r.calendar.calendarIdentifier ?: @"",
                @"kind": @"reminder",
                @"title": r.title ?: @"",
                @"notes": r.notes ?: @"",
                @"completed": @(r.completed),
                @"priority": sablePriorityFromEK(r.priority),
                @"updatedAtMs": @(modMS),
                @"etag": [NSString stringWithFormat:@"%lld", modMS]
            }, nil);
        }

        EKEvent *ev = nil;
        if (externalId.length > 0) {
            ev = [store eventWithIdentifier:externalId];
        }
        if (!ev) {
            ev = [EKEvent eventWithEventStore:store];
            ev.calendar = cal ?: [store defaultCalendarForNewEvents];
        }
        ev.title = in[@"title"] ?: @"";
        ev.notes = in[@"notes"] ?: @"";
        ev.allDay = [in[@"allDay"] boolValue];
        long long startMS = [in[@"startAt"] longLongValue];
        NSDate *start = sableDateFromMS(startMS);
        ev.startDate = start;
        NSNumber *endNum = in[@"endAt"];
        if (endNum && ![endNum isKindOfClass:[NSNull class]]) {
            ev.endDate = sableDateFromMS([endNum longLongValue]);
        } else {
            ev.endDate = [start dateByAddingTimeInterval:3600];
        }
        NSError *saveErr = nil;
        if (![store saveEvent:ev span:EKSpanThisEvent commit:YES error:&saveErr]) {
            return sableJSONResult(nil, saveErr);
        }
        long long modMS = sableDateToMS(ev.lastModifiedDate ?: [NSDate date]);
        return sableJSONResult(@{
            @"externalId": ev.eventIdentifier ?: @"",
            @"targetId": ev.calendar.calendarIdentifier ?: @"",
            @"kind": @"calendar",
            @"title": ev.title ?: @"",
            @"notes": ev.notes ?: @"",
            @"startAt": @(sableDateToMS(ev.startDate)),
            @"endAt": @(sableDateToMS(ev.endDate)),
            @"allDay": @(ev.allDay),
            @"updatedAtMs": @(modMS),
            @"etag": [NSString stringWithFormat:@"%lld", modMS]
        }, nil);
    }
}

char *sable_ek_remove_item(const char *kind, const char *external_id) {
    @autoreleasepool {
        EKEventStore *store = sableSharedEventStore();
        NSString *eid = external_id ? [NSString stringWithUTF8String:external_id] : @"";
        if (eid.length == 0) {
            return sableJSONResult(@{@"removed": @YES}, nil);
        }
        NSError *err = nil;
        if (kind && strcmp(kind, "reminder") == 0) {
            EKCalendarItem *item = [store calendarItemWithIdentifier:eid];
            if ([item isKindOfClass:[EKReminder class]]) {
                if (![store removeReminder:(EKReminder *)item commit:YES error:&err]) {
                    return sableJSONResult(nil, err);
                }
            }
            return sableJSONResult(@{@"removed": @YES}, nil);
        }
        EKEvent *ev = [store eventWithIdentifier:eid];
        if (ev) {
            if (![store removeEvent:ev span:EKSpanThisEvent commit:YES error:&err]) {
                return sableJSONResult(nil, err);
            }
        }
        return sableJSONResult(@{@"removed": @YES}, nil);
    }
}

static id sableChangeObserver = nil;

void sable_ek_start_observing(void) {
    @autoreleasepool {
        if (sableChangeObserver) return;
        EKEventStore *store = sableSharedEventStore();
        sableChangeObserver = [[NSNotificationCenter defaultCenter]
            addObserverForName:EKEventStoreChangedNotification
                        object:store
                         queue:nil
                    usingBlock:^(NSNotification *note) {
                        (void)note;
                        sableEventKitStoreChanged();
                    }];
    }
}

void sable_ek_stop_observing(void) {
    @autoreleasepool {
        if (!sableChangeObserver) return;
        [[NSNotificationCenter defaultCenter] removeObserver:sableChangeObserver];
        sableChangeObserver = nil;
    }
}
