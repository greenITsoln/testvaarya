/** Screen ID → { route, role, impl, demo, live, ref, viewport } */
export const EXCLUDED = new Set(['W11', 'A27', 'D01', 'D02', 'D03', 'D04', 'D05'])

export const ROUTES = {
  P01: { route: '/', role: 'public', impl: 'web/src/public/pages/HomePage.tsx', demo: true, live: true, ref: 'P01.png', vp: '1440x900' },
  P02: { route: '/gifts', role: 'public', impl: 'web/src/public/pages/GiftsPage.tsx', demo: true, live: true, ref: 'P02.png', vp: '1440x900' },
  P03: { route: '/gifts/lucknow-treats-trio', role: 'public', impl: 'web/src/public/pages/GiftDetailPage.tsx', demo: true, live: true, ref: 'P03.png', vp: '1440x900' },
  P06: { route: '/how', role: 'public', impl: 'web/src/public/pages/HowPage.tsx', demo: true, live: true, ref: 'P06.png', vp: '1440x900' },
  P08: { route: '/faq', role: 'public', impl: 'web/src/public/pages/FaqPage.tsx', demo: true, live: true, ref: 'P08.png', vp: '1440x900' },
  P09: { route: '/enquiry', role: 'public', impl: 'web/src/public/pages/EnquiryPage.tsx', demo: true, live: true, ref: 'P09.png', vp: '1440x900' },
  P11: { route: '/login/help', role: 'public', impl: 'web/src/public/pages/LoginHelpPage.tsx', demo: true, live: true, ref: 'P11.png', vp: '1440x900' },
  M01: { route: '/', role: 'public', impl: 'web/src/public/pages/HomePage.tsx', demo: true, live: true, ref: 'M01.png', vp: '390x844' },
  L01: { route: '/login/company', role: 'auth', impl: 'web/src/company/pages/CompanyAuthPage.tsx', demo: true, live: true, ref: 'L01.png', vp: '1440x900' },
  L03: { route: '/login/recipient', role: 'auth', impl: 'web/src/public/pages/LoginRecipientHelpPage.tsx', demo: true, live: true, ref: 'L03.png', vp: '1440x900' },
  L04: { route: '/internal/admin/login', role: 'auth', impl: 'web/src/auth/AdminAuth.tsx', demo: true, live: true, ref: 'L04.png', vp: '1440x900' },
  H01: { route: '/app/company', role: 'company', impl: 'web/src/company/pages/CompanyDashboardPage.tsx', demo: true, live: false, ref: 'H01.png', vp: '1440x900', setup: 'demoCompany' },
  'H01-E': { route: '/app/company', role: 'company', impl: 'web/src/company/pages/CompanyDashboardPage.tsx', demo: true, live: false, ref: 'H01-E.png', vp: '1440x900', setup: 'demoCompanyFirst' },
  H03: { route: '/app/company/campaigns', role: 'company', impl: 'web/src/company/pages/CompanyCampaignsPage.tsx', demo: true, live: false, ref: 'H03.png', vp: '1440x900', setup: 'demoCompany' },
  M02: { route: '/app/company', role: 'company', impl: 'web/src/company/components/WorkspaceShell.tsx', demo: true, live: false, ref: 'M02.png', vp: '390x844', setup: 'demoCompany' },
  W01: { route: '/app/company/campaigns/*/wizard', role: 'company', impl: 'web/src/company/pages/CampaignWizardPage.tsx', demo: true, live: false, ref: 'W01.png', vp: '1440x900', setup: 'demoWizard' },
  R02: { route: '/app/demo/employee', role: 'recipient', impl: 'web/src/demo/employee/EmployeeJourneyPage.tsx', demo: true, live: false, ref: 'R02.png', vp: '1440x900', setup: 'demoEmployee' },
  M03: { route: '/app/demo/employee', role: 'recipient', impl: 'web/src/demo/employee/EmployeeJourneyPage.tsx', demo: true, live: false, ref: 'M03.png', vp: '390x844', setup: 'demoEmployee' },
  A01: { route: '/internal/admin/overview', role: 'admin', impl: 'web/src/auth/AdminOverviewPage.tsx', demo: true, live: true, ref: 'A01.png', vp: '1440x900' },
  A07: { route: '/internal/admin/catalogue', role: 'admin', impl: 'web/src/auth/AdminCatalogue.tsx', demo: true, live: true, ref: 'A07.png', vp: '1440x900' },
  A10: { route: '/internal/admin/orders', role: 'admin', impl: 'web/src/auth/AdminOrders.tsx', demo: true, live: true, ref: 'A10.png', vp: '1440x900' },
  A18: { route: '/internal/admin/support', role: 'admin', impl: 'web/src/auth/AdminSupport.tsx', demo: true, live: true, ref: 'A18.png', vp: '1440x900' },
  A23: { route: '/internal/admin/settings', role: 'admin', impl: 'web/src/auth/AdminCatalogue.tsx', demo: true, live: true, ref: 'A23.png', vp: '1440x900' },
  A29: { route: '/internal/admin/communications', role: 'admin', impl: 'web/src/auth/AdminCommunications.tsx', demo: true, live: true, ref: 'A29.png', vp: '1440x900' },
}