import commonJa from './locales/ja/common.json'
import authJa from './locales/ja/auth.json'
import calendarJa from './locales/ja/calendar.json'
import eventJa from './locales/ja/event.json'
import eventshareJa from './locales/ja/eventshare.json'
import shareJa from './locales/ja/share.json'
import tagJa from './locales/ja/tag.json'
import accountJa from './locales/ja/account.json'
import freebusyJa from './locales/ja/freebusy.json'
import commonEn from './locales/en/common.json'
import authEn from './locales/en/auth.json'
import calendarEn from './locales/en/calendar.json'
import eventEn from './locales/en/event.json'
import eventshareEn from './locales/en/eventshare.json'
import shareEn from './locales/en/share.json'
import tagEn from './locales/en/tag.json'
import accountEn from './locales/en/account.json'
import freebusyEn from './locales/en/freebusy.json'

export const resources = {
  ja: {
    common: commonJa,
    auth: authJa,
    calendar: calendarJa,
    event: eventJa,
    eventshare: eventshareJa,
    share: shareJa,
    tag: tagJa,
    account: accountJa,
    freebusy: freebusyJa,
  },
  en: {
    common: commonEn,
    auth: authEn,
    calendar: calendarEn,
    event: eventEn,
    eventshare: eventshareEn,
    share: shareEn,
    tag: tagEn,
    account: accountEn,
    freebusy: freebusyEn,
  },
} as const
