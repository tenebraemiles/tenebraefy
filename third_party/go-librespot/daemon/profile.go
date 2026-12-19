package daemon

import (
	"context"
	"time"
)

// ApiRequestTypeUserProfile asks for the logged-in user's display name and
// avatar image URL. It is answered with a *spclient.UserProfile.
const ApiRequestTypeUserProfile ApiRequestType = "user_profile"

const userProfileTimeout = 15 * time.Second

func (p *AppPlayer) handleUserProfile(req ApiRequest) (any, error) {
	reply := apiReply(req)
	spc := p.sess.Spclient()
	username := p.sess.Username()
	p.goDetached(userProfileTimeout, func(ctx context.Context) {
		profile, err := spc.UserProfile(ctx, username)
		reply.done(profile, err)
	})
	return nil, errReplyDeferred
}
